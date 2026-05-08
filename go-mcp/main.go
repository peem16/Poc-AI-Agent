package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// ── MCP types (JSON-RPC 2.0 base) ──────────────────────────────────────────

type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ── Tool registry ──────────────────────────────────────────────────────────

var tools = []Tool{
	{
		Name:        "get_fx_rate",
		Description: "Get current FX rate between two currencies",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"from": map[string]any{"type": "string"},
				"to":   map[string]any{"type": "string"},
			},
			"required": []string{"from", "to"},
		},
	},
	{
		Name:        "ai_agent",
		Description: "Multi-step AI agent with RAG — proxied to Python LangGraph service",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task":    map[string]any{"type": "string"},
				"context": map[string]any{"type": "string"},
			},
			"required": []string{"task"},
		},
	},
}

// ── Handlers ───────────────────────────────────────────────────────────────

func handleListTools() any {
	return map[string]any{"tools": tools}
}

func handleCallTool(params json.RawMessage) (any, *Error) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &Error{Code: -32600, Message: "invalid params"}
	}

	switch p.Name {
	case "get_fx_rate":
		// simple Go tool — no Python needed
		return getFXRate(p.Arguments)
	case "ai_agent":
		// proxy to Python LangGraph service
		return proxyToAgent(p.Arguments)
	default:
		return nil, &Error{Code: -32601, Message: fmt.Sprintf("tool not found: %s", p.Name)}
	}
}

// ── Tool implementations ───────────────────────────────────────────────────

func getFXRate(args map[string]any) (any, *Error) {
	from, _ := args["from"].(string)
	to, _ := args["to"].(string)
	// mock — replace with real FX API call
	return map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": fmt.Sprintf("1 %s = 33.25 %s (mock)", from, to)},
		},
	}, nil
}

func proxyToAgent(args map[string]any) (any, *Error) {
	body, _ := json.Marshal(args)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(
		"http://python-agent:8000/run", // Python service
		"application/json",
		jsonReader(body),
	)
	if err != nil {
		return nil, &Error{Code: -32000, Message: fmt.Sprintf("agent unavailable: %v", err)}
	}
	defer resp.Body.Close()

	var result map[string]any
	json.NewDecoder(resp.Body).Decode(&result)
	return result, nil
}

// ── MCP dispatcher ─────────────────────────────────────────────────────────

func dispatch(req Request) Response {
	base := Response{JSONRPC: "2.0", ID: req.ID}

	switch req.Method {
	case "initialize":
		base.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "go-mcp", "version": "1.0.0"},
		}
	case "tools/list":
		base.Result = handleListTools()
	case "tools/call":
		result, mcpErr := handleCallTool(req.Params)
		if mcpErr != nil {
			base.Error = mcpErr
		} else {
			base.Result = result
		}
	default:
		base.Error = &Error{Code: -32601, Message: "method not found"}
	}
	return base
}

// ── HTTP transport ─────────────────────────────────────────────────────────

func mcpHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(400)
		return
	}
	resp := dispatch(req)
	json.NewEncoder(w).Encode(resp)
}

func main() {
	http.HandleFunc("/mcp", mcpHandler)
	log.Println("Go MCP server listening on :3000")
	log.Fatal(http.ListenAndServe(":3000", nil))
}

func jsonReader(b []byte) *jsonBuf { return &jsonBuf{b: b} }

type jsonBuf struct{ b []byte; pos int }
func (j *jsonBuf) Read(p []byte) (int, error) {
	if j.pos >= len(j.b) { return 0, fmt.Errorf("EOF") }
	n := copy(p, j.b[j.pos:]); j.pos += n; return n, nil
}
