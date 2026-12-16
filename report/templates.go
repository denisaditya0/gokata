package report

import (
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"os"
	"path/filepath"
	"text/template"
)

// TemplatesArtifact stores the per-run template set, so workspace runs keep
// their checkout templates after the run finishes.
const TemplatesArtifact = "report-templates.json"

// Templates maps a report format to its client template text.
type Templates map[string]string

// LoadTemplates reads plugins.report.templates. Paths are relative to
// suiteRoot unless absolute. A missing templates block returns nil, nil.
func LoadTemplates(plugins map[string]map[string]any, suiteRoot string) (Templates, error) {
	raw, present := plugins["report"]["templates"]
	if !present {
		return nil, nil
	}
	paths, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("report: plugins.report.templates must map a format to a path")
	}
	templates := Templates{}
	for format, value := range paths {
		if format != "html" && format != "markdown" {
			return nil, fmt.Errorf("report: unknown template format %q", format)
		}
		path, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("report: plugins.report.templates.%s must be a path", format)
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(suiteRoot, path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("report: template %s: %w", format, err)
		}
		text := string(data)
		if format == "html" {
			if _, err := htmltemplate.New("client-html-report").Parse(text); err != nil {
				return nil, fmt.Errorf("report: html template: %w", err)
			}
		} else if _, err := template.New("client-report").Parse(text); err != nil {
			return nil, fmt.Errorf("report: template: %w", err)
		}
		templates[format] = text
	}
	return templates, nil
}

// ApplyTemplates loads client template files from plugins.report.templates
// into the process templates used by Render.
func ApplyTemplates(plugins map[string]map[string]any, suiteRoot string) error {
	templates, err := LoadTemplates(plugins, suiteRoot)
	if err != nil {
		return err
	}
	if templates == nil {
		return nil
	}
	for format, text := range templates {
		if format == "html" {
			err = RegisterHTMLTemplate(text)
		} else {
			err = RegisterTemplate(text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// EncodeTemplates serialises a template set for the run artifact.
func EncodeTemplates(templates Templates) ([]byte, error) {
	return json.Marshal(templates)
}

// ParseTemplates decodes a stored template set.
func ParseTemplates(data []byte) (Templates, error) {
	var templates Templates
	if err := json.Unmarshal(data, &templates); err != nil {
		return nil, fmt.Errorf("report: templates: %w", err)
	}
	if templates == nil {
		templates = Templates{}
	}
	return templates, nil
}
