package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Serve runs one LSP session. Only JSON-RPC frames go to out; diagnostics
// belong to the caller's stderr, never stdout.
func Serve(in io.Reader, out io.Writer, errOut io.Writer, idx *Index) error {
	reader := bufio.NewReader(in)
	server := &Server{index: idx, docs: map[string]string{}, out: bufio.NewWriter(out)}
	for {
		body, err := readFrame(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var req request
		if err := json.Unmarshal(body, &req); err != nil {
			data, marshalErr := json.Marshal(response{
				JSONRPC: "2.0",
				ID:      nullResult,
				Error:   &responseError{Code: -32700, Message: "parse error"},
			})
			if marshalErr != nil {
				return marshalErr
			}
			if err := writeFrame(server.out, data); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			if err := server.notify(req.Method, req.Params); err != nil {
				fmt.Fprintf(errOut, "gokata-ls: %v\n", err)
			}
			if req.Method == "exit" {
				return nil
			}
			continue
		}
		response, err := json.Marshal(server.handle(req))
		if err != nil {
			return err
		}
		if err := writeFrame(server.out, response); err != nil {
			return err
		}
	}
}

// Server owns the open documents and the single stdout writer.
type Server struct {
	index *Index
	docs  map[string]string
	out   *bufio.Writer
}

func (s *Server) notify(method string, params json.RawMessage) error {
	switch method {
	case "initialized", "exit":
		return nil
	case "textDocument/didOpen":
		var p didOpenParams
		if err := json.Unmarshal(params, &p); err != nil {
			return err
		}
		s.docs[p.TextDocument.URI] = p.TextDocument.Text
	case "textDocument/didChange":
		var p didChangeParams
		if err := json.Unmarshal(params, &p); err != nil {
			return err
		}
		if len(p.ContentChanges) > 0 {
			s.docs[p.TextDocument.URI] = p.ContentChanges[0].Text
		}
	case "textDocument/didClose":
		var p didChangeParams
		if err := json.Unmarshal(params, &p); err != nil {
			return err
		}
		delete(s.docs, p.TextDocument.URI)
	}
	return nil
}

func (s *Server) handle(req request) response {
	resp := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		result, _ := json.Marshal(initializeResult{Capabilities: capabilities{
			TextDocumentSync:   1, // full document sync
			CompletionProvider: struct{}{},
			DefinitionProvider: true,
			PositionEncoding:   "utf-8",
		}})
		resp.Result = result
	case "textDocument/completion", "textDocument/definition":
		var p textDocumentPositionParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &responseError{Code: -32602, Message: "invalid params"}
			return resp
		}
		ctx := stepAt(s.docs[p.TextDocument.URI], p.Position.Line, p.Position.Character)
		if req.Method == "textDocument/completion" {
			resp.Result = completionResult(s.index, ctx)
		} else {
			resp.Result = definitionResult(s.index, s.docs[p.TextDocument.URI], p.Position.Line)
		}
	case "shutdown":
		resp.Result = nullResult
	default:
		resp.Error = &responseError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}

func readFrame(r *bufio.Reader) ([]byte, error) {
	length := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			value := strings.TrimSpace(line[len("content-length:"):])
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("invalid Content-Length %q", value)
			}
			length = n
		}
	}
	if length == 0 {
		return nil, errors.New("missing Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

func writeFrame(w *bufio.Writer, body []byte) error {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	return w.Flush()
}
