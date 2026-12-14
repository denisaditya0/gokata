package report

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
	"sync"
	"text/template"

	"github.com/denisaditya0/gokata/events"
)

// Renderer produces one report format from a normalised result.
type Renderer func(RunResult) ([]byte, error)

var (
	renderers   = map[string]Renderer{}
	renderersMu sync.RWMutex
)

// Register installs a format. Clients add their own HTML/PDF/Markdown
// renderers here instead of editing the core (D12).
func Register(name string, r Renderer) error {
	if name == "" || r == nil {
		return fmt.Errorf("report: invalid renderer")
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
}

func renderJSON(result RunResult) ([]byte, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return json.MarshalIndent(events.Redact(generic), "", "  ")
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
	markdownMu   sync.RWMutex
	markdownTmpl = template.Must(template.New("report").Parse(defaultMarkdown))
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
	var b bytes.Buffer
	if err := tmpl.Execute(&b, result); err != nil {
		return nil, err
	}
	return []byte(strings.TrimRight(b.String(), "\n") + "\n"), nil
}
