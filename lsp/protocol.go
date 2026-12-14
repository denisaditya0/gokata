package lsp

import "encoding/json"

// Only the subset of LSP used by gokata-ls is declared here. All positions are
// zero-based, as required by the protocol.
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *responseError  `json:"error,omitempty"`
}

type responseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type documentRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string        `json:"uri"`
	Range documentRange `json:"range"`
}

const (
	completionValue      = 12
	completionEnumMember = 20
)

type completionItem struct {
	Label string `json:"label"`
	Kind  int    `json:"kind"`
}

type completionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []completionItem `json:"items"`
}

type textDocumentItem struct {
	URI  string `json:"uri"`
	Text string `json:"text"`
}

type didOpenParams struct {
	TextDocument textDocumentItem `json:"textDocument"`
}

type contentChange struct {
	Text string `json:"text"`
}

type didChangeParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	ContentChanges []contentChange `json:"contentChanges"`
}

type textDocumentPositionParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position position `json:"position"`
}

type capabilities struct {
	TextDocumentSync   int    `json:"textDocumentSync"`
	CompletionProvider any    `json:"completionProvider"`
	DefinitionProvider bool   `json:"definitionProvider"`
	PositionEncoding   string `json:"positionEncoding,omitempty"`
}

type initializeResult struct {
	Capabilities capabilities `json:"capabilities"`
}

var nullResult = json.RawMessage("null")
