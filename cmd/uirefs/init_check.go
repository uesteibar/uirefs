package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultOllamaURL = "http://127.0.0.1:11434"
	envOllamaURL     = "UIREFS_OLLAMA_URL" // tests and unusual installs
	ollamaEmbedPath  = "/v1/embeddings"
	suggestedModel   = "nomic-embed-text"
)

// preferredEmbedModels are tried in this order; any other model whose name
// contains "embed" is the fallback.
var preferredEmbedModels = []string{"nomic-embed-text", "all-minilm", "mxbai-embed-large"}

// ollamaState is what the local Ollama said.
type ollamaState struct {
	Reachable bool
	Model     string // empty when no embedding model is installed
}

// detectOllama asks Ollama which models it has.
func detectOllama(client *http.Client, baseURL string) ollamaState {
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/tags")
	if err != nil {
		return ollamaState{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ollamaState{}
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&tags) != nil {
		return ollamaState{}
	}
	st := ollamaState{Reachable: true}
	names := make([]string, 0, len(tags.Models))
	for _, m := range tags.Models {
		names = append(names, m.Name)
	}
	base := func(name string) string { return strings.SplitN(name, ":", 2)[0] }
	for _, want := range preferredEmbedModels {
		for _, n := range names {
			if base(n) == want {
				st.Model = n
				return st
			}
		}
	}
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), "embed") {
			st.Model = n
			return st
		}
	}
	return st
}

// smokeTest talks to the service over MCP like an agent would: initialize,
// tools/list and the guide tool. It returns the number of tools.
func smokeTest(client *http.Client, mcpURL string) (int, error) {
	rpc := func(id int, method string, params any) (json.RawMessage, error) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", method, resp.StatusCode)
		}
		raw = bytes.TrimSpace(raw)
		if rest, ok := bytes.CutPrefix(raw, []byte("data:")); ok { // event-stream framing
			raw, _, _ = bytes.Cut(bytes.TrimSpace(rest), []byte("\n"))
		}
		var env struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, fmt.Errorf("%s: not JSON-RPC", method)
		}
		if env.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, env.Error.Message)
		}
		return env.Result, nil
	}

	res, err := rpc(1, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "uirefs-init", "version": "1"},
	})
	if err != nil {
		return 0, err
	}
	var info struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if json.Unmarshal(res, &info) != nil || info.ServerInfo.Name != "uirefs" {
		return 0, fmt.Errorf("initialize: %s is not a uirefs server", mcpURL)
	}

	res, err = rpc(2, "tools/list", map[string]any{})
	if err != nil {
		return 0, err
	}
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if json.Unmarshal(res, &list) != nil {
		return 0, fmt.Errorf("tools/list: unreadable answer")
	}
	have := map[string]bool{}
	for _, t := range list.Tools {
		have[t.Name] = true
	}
	for _, need := range []string{"search", "add", "guide"} {
		if !have[need] {
			return 0, fmt.Errorf("tools/list: tool %q is missing", need)
		}
	}

	res, err = rpc(3, "tools/call", map[string]any{"name": "guide", "arguments": map[string]any{}})
	if err != nil {
		return 0, err
	}
	if !strings.Contains(string(res), "usage guide") || strings.Contains(string(res), `"isError":true`) {
		return 0, fmt.Errorf("guide: unexpected answer")
	}
	return len(list.Tools), nil
}

// waitHealthy polls the API until it answers 200 or the time is up.
func waitHealthy(client *http.Client, baseURL string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		resp, err := client.Get(baseURL + "/api/references")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}
