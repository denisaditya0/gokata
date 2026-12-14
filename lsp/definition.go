package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/denisaditya0/gokata/astx"
)

func definitionResult(idx *Index, text string, line int) json.RawMessage {
	pairs := stepPairs(text, line)
	service, endpoint := pairs["service"], pairs["endpoint"]
	if service == "" || endpoint == "" {
		return nullResult
	}
	source, ok := idx.sourceFor(service, endpoint)
	if !ok {
		return nullResult
	}
	file, line := astx.ParseSource(source)
	if file == "" || line <= 0 {
		return nullResult
	}
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(idx.root, path)
	}
	loc := location{
		URI:   fileURI(path),
		Range: documentRange{Start: position{Line: line - 1}, End: position{Line: line - 1}},
	}
	data, err := json.Marshal(loc)
	if err != nil {
		return nullResult
	}
	return data
}

func fileURI(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return "file://" + slash
}
