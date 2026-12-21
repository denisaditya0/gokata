package report

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	htmltemplate "html/template"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/denisaditya0/gokata/events"
)

// Renderer produces one report format from a normalized result.
type Renderer func(RunResult) ([]byte, error)

var (
	renderers   = map[string]Renderer{}
	renderersMu sync.RWMutex
)

// Register installs a format. Clients replace the built-in HTML and markdown
// layouts through RegisterHTMLTemplate/RegisterTemplate; new formats register
// here (D12).
func Register(name string, r Renderer) error {
	if name == "" || r == nil {
		return fmt.Errorf("report: renderer name and function are required")
	}
	renderersMu.Lock()
	defer renderersMu.Unlock()
	if _, exists := renderers[name]; exists {
		return fmt.Errorf("report: renderer %q already registered", name)
	}
	renderers[name] = r
	return nil
}

func Render(name string, result RunResult) ([]byte, error) {
	return renderRegistered(name, redactResult(events.NewRedactor(), result))
}

// RenderWith renders with a per-run template set. A nil map keeps the process
// templates (Render behavior); a non-nil map scopes html/markdown to those
// templates and built-in defaults, ignoring process templates.
func RenderWith(name string, result RunResult, templates Templates) ([]byte, error) {
	if templates == nil {
		return Render(name, result)
	}
	result = redactResult(events.NewRedactor(), result)
	switch name {
	case "markdown":
		return renderMarkdownWith(result, templates["markdown"])
	case "html":
		return renderHTMLWith(result, templates["html"])
	}
	return renderRegistered(name, result)
}

func renderRegistered(name string, result RunResult) ([]byte, error) {
	renderersMu.RLock()
	r, ok := renderers[name]
	renderersMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("report: unknown renderer %q", name)
	}
	return r(result)
}

func init() {
	_ = Register("json", renderJSON)
	_ = Register("junit", renderJUnit)
	_ = Register("markdown", renderMarkdown)
	_ = Register("html", renderHTML)
}

func renderJSON(result RunResult) ([]byte, error) {
	// Render has already redacted the result with one environment snapshot.
	return json.MarshalIndent(result, "", "  ")
}

// JUnit XML is the format CI dashboards ingest without extra tooling.
type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name    string        `xml:"name,attr"`
	Failure *junitFailure `xml:"failure,omitempty"`
	Skipped *junitSkipped `xml:"skipped,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

type junitSkipped struct {
	Message string `xml:"message,attr,omitempty"`
}

func renderJUnit(result RunResult) ([]byte, error) {
	suite := junitSuite{Name: result.Suite, Tests: len(result.Specs)}
	var out junitSuites
	for _, spec := range result.Specs {
		item := junitCase{Name: spec.Name}
		switch spec.State {
		case "failed", "panicked", "timedout", "aborted", "interrupted", "error":
			item.Failure = &junitFailure{Message: spec.Message, Text: spec.State}
			suite.Failures++
			out.Failures++
		case "skipped", "pending", "ignored":
			item.Skipped = &junitSkipped{Message: spec.Message}
			suite.Skipped++
			out.Skipped++
		}
		suite.Cases = append(suite.Cases, item)
	}
	out.Tests = len(result.Specs)
	out.Suites = []junitSuite{suite}

	var b bytes.Buffer
	b.WriteString(xml.Header)
	enc := xml.NewEncoder(&b)
	enc.Indent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

const defaultMarkdown = `# {{.Suite}} ({{.RunID}})

Status: {{.Status}}

{{range .Specs}}- {{.State}} {{.Name}}{{if .Message}}: {{.Message}}{{end}}
{{end}}`

var (
	defaultMarkdownTmpl = template.Must(template.New("report").Parse(defaultMarkdown))
	markdownMu          sync.RWMutex
	markdownTmpl        = defaultMarkdownTmpl
)

// RegisterTemplate lets a client replace the markdown layout without changing
// the model or the renderer registry.
func RegisterTemplate(text string) error {
	tmpl, err := template.New("client-report").Parse(text)
	if err != nil {
		return fmt.Errorf("report: template: %w", err)
	}
	markdownMu.Lock()
	markdownTmpl = tmpl
	markdownMu.Unlock()
	return nil
}

func renderMarkdown(result RunResult) ([]byte, error) {
	markdownMu.RLock()
	tmpl := markdownTmpl
	markdownMu.RUnlock()
	return executeMarkdown(tmpl, result)
}

func renderMarkdownWith(result RunResult, text string) ([]byte, error) {
	tmpl := defaultMarkdownTmpl
	if text != "" {
		parsed, err := template.New("client-report").Parse(text)
		if err != nil {
			return nil, fmt.Errorf("report: template: %w", err)
		}
		tmpl = parsed
	}
	return executeMarkdown(tmpl, result)
}

func executeMarkdown(tmpl *template.Template, result RunResult) ([]byte, error) {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, result); err != nil {
		return nil, err
	}
	return []byte(strings.TrimRight(b.String(), "\n") + "\n"), nil
}

const defaultHTML = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>Run report</title></head>
<body>
<h1>{{.Suite}}</h1>
<p><code>{{.RunID}}</code> — <strong>{{.Status}}</strong> — started {{.StartedAt}}, {{.Duration}}</p>
<p>{{.Passed}} passed · {{.Failed}} failed · {{.Skipped}} skipped</p>
<table>
<tr><th>Scenario</th><th>State</th><th>Duration</th><th>Message</th></tr>
{{range .Specs}}<tr><td>{{.Name}}</td><td>{{.State}}</td><td>{{.Duration}}</td><td>{{.Message}}</td></tr>
{{end}}</table>
</body>
</html>
`

var (
	defaultHTMLTmpl = htmltemplate.Must(htmltemplate.New("html-report").Parse(defaultHTML))
	htmlMu          sync.RWMutex
	htmlTmpl        = defaultHTMLTmpl
)

// RegisterHTMLTemplate replaces the HTML layout. Client templates are trusted
// files from the suite repo; html/template escapes every data field.
func RegisterHTMLTemplate(text string) error {
	tmpl, err := htmltemplate.New("client-html-report").Parse(text)
	if err != nil {
		return fmt.Errorf("report: html template: %w", err)
	}
	htmlMu.Lock()
	htmlTmpl = tmpl
	htmlMu.Unlock()
	return nil
}

type htmlView struct {
	RunID, Suite, Status, StartedAt, Duration string
	Passed, Failed, Skipped                   int
	Specs                                     []Spec
}

func renderHTML(result RunResult) ([]byte, error) {
	htmlMu.RLock()
	tmpl := htmlTmpl
	htmlMu.RUnlock()
	return executeHTML(tmpl, result)
}

func renderHTMLWith(result RunResult, text string) ([]byte, error) {
	tmpl := defaultHTMLTmpl
	if text != "" {
		parsed, err := htmltemplate.New("client-html-report").Parse(text)
		if err != nil {
			return nil, fmt.Errorf("report: html template: %w", err)
		}
		tmpl = parsed
	}
	return executeHTML(tmpl, result)
}

func executeHTML(tmpl *htmltemplate.Template, result RunResult) ([]byte, error) {
	startedAt := "unknown"
	if !result.StartedAt.IsZero() {
		startedAt = result.StartedAt.Format(time.RFC3339)
	}
	view := htmlView{
		RunID: result.RunID, Suite: result.Suite, Status: result.Status,
		StartedAt: startedAt, Duration: result.Duration, Specs: result.Specs,
	}
	for _, spec := range result.Specs {
		switch spec.State {
		case "passed":
			view.Passed++
		case "failed", "panicked", "timedout", "aborted", "interrupted", "error":
			view.Failed++
		case "skipped", "pending", "ignored":
			view.Skipped++
		}
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, view); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
