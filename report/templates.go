package report

import (
	"fmt"
	"os"
	"path/filepath"
)

// ApplyTemplates loads client template files from plugins.report.templates.
// Paths are relative to suiteRoot unless absolute. Unknown formats and missing
// files fail before any template is replaced.
func ApplyTemplates(plugins map[string]map[string]any, suiteRoot string) error {
	raw, present := plugins["report"]["templates"]
	if !present {
		return nil
	}
	paths, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("report: plugins.report.templates must map a format to a path")
	}
	type templateFile struct {
		format, text string
	}
	files := []templateFile{}
	for format, value := range paths {
		if format != "html" && format != "markdown" {
			return fmt.Errorf("report: unknown template format %q", format)
		}
		path, ok := value.(string)
		if !ok {
			return fmt.Errorf("report: plugins.report.templates.%s must be a path", format)
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(suiteRoot, path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("report: template %s: %w", format, err)
		}
		files = append(files, templateFile{format, string(data)})
	}
	for _, file := range files {
		var err error
		if file.format == "html" {
			err = RegisterHTMLTemplate(file.text)
		} else {
			err = RegisterTemplate(file.text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
