package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type initializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools struct {
			ListChanged bool `json:"listChanged"`
		} `json:"tools"`
	} `json:"capabilities"`
	ServerInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
}

// Serve runs one MCP session. Only JSON-RPC messages go to out; diagnostics
// belong on errOut.
func Serve(in io.Reader, out io.Writer, errOut io.Writer, srv *Server) error {
	reader := bufio.NewReader(in)
	writer := bufio.NewWriter(out)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(bytes.TrimSpace(line)) > 0 {
			var req request
			if unmarshalErr := json.Unmarshal(line, &req); unmarshalErr != nil {
				if writeErr := writeMessage(writer, parseError()); writeErr != nil {
					return writeErr
				}
			} else if len(req.ID) == 0 || string(req.ID) == "null" {
				// Notifications get no response.
			} else if message := srv.handle(req); len(message) > 0 {
				if writeErr := writeMessage(writer, message); writeErr != nil {
					return writeErr
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func (s *Server) handle(req request) (message []byte) {
	resp := response{JSONRPC: "2.0", ID: req.ID}
	defer func() {
		if recovered := recover(); recovered != nil {
			message, _ = json.Marshal(response{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  mustJSON(resultText(fmt.Sprintf("tool failed: %v", recovered), true)),
			})
		}
	}()

	switch req.Method {
	case "ping":
		resp.Result = json.RawMessage("{}")
	case "initialize":
		var result initializeResult
		result.ProtocolVersion = protocolVersion
		result.Capabilities.Tools.ListChanged = false
		result.ServerInfo.Name = "gokata"
		result.ServerInfo.Version = s.Version
		resp.Result = mustJSON(result)
	case "tools/list":
		resp.Result = mustJSON(toolsListResult{Tools: toolDescriptors()})
	case "tools/call":
		var params callParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &responseError{Code: -32602, Message: "invalid params"}
			break
		}
		if params.Name == "" {
			resp.Error = &responseError{Code: -32602, Message: "missing tool name"}
			break
		}
		resp.Result = mustJSON(s.callTool(params))
	default:
		resp.Error = &responseError{Code: -32601, Message: "method not found: " + req.Method}
	}
	message, _ = json.Marshal(resp)
	return message
}

func parseError() []byte {
	message, _ := json.Marshal(response{
		JSONRPC: "2.0",
		ID:      json.RawMessage("null"),
		Error:   &responseError{Code: -32700, Message: "parse error"},
	})
	return message
}

func writeMessage(w *bufio.Writer, message []byte) error {
	if _, err := w.Write(message); err != nil {
		return err
	}
	if err := w.WriteByte('\n'); err != nil {
		return err
	}
	return w.Flush()
}

func mustJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return data
}
