package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uesteibar/uirefs/internal/store"
)

var png1x1 = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

const testGuide = "# uirefs guide\n\nSearch, get, add, verify.\n"

func testServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	st, err := store.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mux := http.NewServeMux()
	s := New(st, testGuide, "test")
	s.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, s
}

// call sends one JSON-RPC request and returns the decoded result or error.
func call(t *testing.T, srv *httptest.Server, method string, params any) (map[string]any, map[string]any) {
	t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		body["params"] = params
	}
	raw, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+"/mcp", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type = %q", ct)
	}
	var env struct {
		Result map[string]any  `json:"result"`
		Error  *map[string]any `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	if env.Error != nil {
		return nil, *env.Error
	}
	return env.Result, nil
}

func toolCall(t *testing.T, srv *httptest.Server, name string, args any) (string, bool, []map[string]any) {
	t.Helper()
	res, rerr := call(t, srv, "tools/call", map[string]any{"name": name, "arguments": args})
	if rerr != nil {
		t.Fatalf("tools/call %s: %v", name, rerr)
	}
	isErr, _ := res["isError"].(bool)
	content, _ := res["content"].([]any)
	var blocks []map[string]any
	var text string
	for _, c := range content {
		b := c.(map[string]any)
		if b["type"] == "text" {
			text, _ = b["text"].(string)
		} else {
			blocks = append(blocks, b)
		}
	}
	return text, isErr, blocks
}

func TestInitialize(t *testing.T) {
	srv, _ := testServer(t)
	res, rerr := call(t, srv, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "0"},
	})
	if rerr != nil {
		t.Fatal(rerr)
	}
	if res["protocolVersion"] != "2025-06-18" {
		t.Errorf("protocolVersion = %v", res["protocolVersion"])
	}
	ins, _ := res["instructions"].(string)
	if !strings.Contains(ins, "guide") || !strings.Contains(ins, "add") {
		t.Errorf("instructions = %q", ins)
	}
	if !strings.Contains(ins, "interactive demo") {
		t.Errorf("instructions do not state the demo rule: %q", ins)
	}
	info := res["serverInfo"].(map[string]any)
	if info["name"] != "uirefs" {
		t.Errorf("serverInfo = %v", info)
	}
	if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
		t.Error("no tools capability")
	}
}

func TestToolsList(t *testing.T) {
	srv, _ := testServer(t)
	res, rerr := call(t, srv, "tools/list", nil)
	if rerr != nil {
		t.Fatal(rerr)
	}
	tools := res["tools"].([]any)
	if len(tools) != 11 {
		t.Fatalf("tools = %d", len(tools))
	}
	want := map[string]bool{}
	for _, tl := range tools {
		tool := tl.(map[string]any)
		want[tool["name"].(string)] = true
		if _, ok := tool["inputSchema"]; !ok {
			t.Errorf("tool %v has no inputSchema", tool["name"])
		}
	}
	for _, n := range []string{"search", "get", "add", "patch", "delete", "list_tags", "guide",
		"inbox_add", "inbox_list", "inbox_claim", "inbox_resolve"} {
		if !want[n] {
			t.Errorf("missing tool %q", n)
		}
	}
	// add and patch repeat the demo rule and point at guide.
	byName := map[string]map[string]any{}
	for _, tl := range tools {
		tool := tl.(map[string]any)
		byName[tool["name"].(string)] = tool
	}
	for _, name := range []string{"add", "patch"} {
		desc := byName[name]["description"].(string)
		if !strings.Contains(desc, "demo") || !strings.Contains(desc, "guide") {
			t.Errorf("%s description does not state the demo rule and point at guide: %q", name, desc)
		}
	}
}

func TestGuideToolAndResource(t *testing.T) {
	srv, _ := testServer(t)
	text, isErr, _ := toolCall(t, srv, "guide", map[string]any{})
	if isErr || text != testGuide {
		t.Fatalf("guide tool: isErr=%v text=%q", isErr, text)
	}
	res, rerr := call(t, srv, "resources/list", nil)
	if rerr != nil {
		t.Fatal(rerr)
	}
	resources := res["resources"].([]any)
	if len(resources) != 1 || resources[0].(map[string]any)["uri"] != "uirefs://guide" {
		t.Fatalf("resources = %v", resources)
	}
	res, rerr = call(t, srv, "resources/read", map[string]any{"uri": "uirefs://guide"})
	if rerr != nil {
		t.Fatal(rerr)
	}
	contents := res["contents"].([]any)
	text, _ = contents[0].(map[string]any)["text"].(string)
	if text != testGuide {
		t.Errorf("resource text = %q", text)
	}
}

func TestAddSearchGetPatchDeleteFlow(t *testing.T) {
	srv, _ := testServer(t)

	// add with a base64 image and a base64 demo.
	added, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type":        "component",
		"title":       "Pricing card",
		"description": "Annual billing toggle done right",
		"behavior":    "the toggle slides in about 300 ms",
		"tags":        []string{"pricing", "toggle"},
		"source_url":  "https://example.com/pricing",
		"assets": []map[string]any{
			{"kind": "image", "role": "primary", "viewport": "1440x900",
				"base64": base64.StdEncoding.EncodeToString(png1x1)},
			{"kind": "demo", "base64": base64.StdEncoding.EncodeToString([]byte("<p>demo</p>"))},
		},
	})
	if isErr || !strings.Contains(added, "r_1") {
		t.Fatalf("add: isErr=%v text=%q", isErr, added)
	}

	// search finds it, with an inline thumbnail.
	text, isErr, blocks := toolCall(t, srv, "search", map[string]any{"query": "annual pricing toggle"})
	if isErr {
		t.Fatalf("search: %s", text)
	}
	if !strings.Contains(text, `"title":"Pricing card"`) || !strings.Contains(text, `"thumb"`) {
		t.Fatalf("search text = %q", text)
	}
	if len(blocks) != 1 || blocks[0]["type"] != "image" {
		t.Fatalf("no inline thumbnail: %+v", blocks)
	}
	if blocks[0]["mimeType"] != "image/png" {
		t.Errorf("thumb mime = %v", blocks[0]["mimeType"])
	}
	if data, _ := blocks[0]["data"].(string); data == "" {
		t.Error("empty thumbnail data")
	}

	// get returns behavior, demo_url, demo_html and inline images.
	text, isErr, blocks = toolCall(t, srv, "get", map[string]any{"id": "r_1"})
	if isErr {
		t.Fatalf("get: %s", text)
	}
	for _, want := range []string{`"behavior":"the toggle slides in about 300 ms"`,
		`"demo_url"`, `"demo_html":"<p>demo</p>"`, `"clip"`, `"source_url"`} {
		if want == `"clip"` {
			if strings.Contains(text, "clip_url") {
				t.Error("clip_url on a reference without a clip")
			}
			continue
		}
		if !strings.Contains(text, want) {
			t.Errorf("get text missing %s", want)
		}
	}
	if len(blocks) != 1 || blocks[0]["type"] != "image" {
		t.Errorf("get images: %+v", blocks)
	}

	// patch accepts any of the five types and rejects anything else.
	bare, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Bare", "description": "d",
		"assets": []map[string]any{
			{"kind": "image", "base64": base64.StdEncoding.EncodeToString(png1x1)},
		},
	})
	if isErr {
		t.Fatalf("add bare: %s", bare)
	}
	_, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_2", "type": "widget"})
	if !isErr {
		t.Fatal("patch to an unknown type must fail")
	}
	if _, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_2", "type": "animation"}); isErr {
		t.Fatal("patch to animation must succeed")
	}

	patched, isErr, blocks := toolCall(t, srv, "patch", map[string]any{"id": "r_1", "behavior": "slides in 200 ms"})
	if isErr || !strings.Contains(patched, `"id":"r_1"`) || !strings.Contains(patched, "slides in 200 ms") {
		t.Fatalf("patch: isErr=%v %q", isErr, patched)
	}
	if len(blocks) != 0 {
		t.Errorf("patch must not return inline images: %d", len(blocks))
	}
	text, isErr, _ = toolCall(t, srv, "get", map[string]any{"id": "r_1"})
	if isErr || !strings.Contains(text, "slides in 200 ms") {
		t.Errorf("behavior not updated: %q", text)
	}

	// list_tags.
	text, isErr, _ = toolCall(t, srv, "list_tags", map[string]any{"type": "component"})
	if isErr || !strings.Contains(text, `"name":"pricing"`) {
		t.Fatalf("list_tags: %q", text)
	}

	// A resource needs no image, demo or source_url, and list_tags accepts its type.
	if text, isErr, _ = toolCall(t, srv, "add", map[string]any{
		"type": "resource", "title": "Isometric set", "description": "animated illustration library",
	}); isErr {
		t.Fatalf("add resource: %s", text)
	}
	if text, isErr, _ = toolCall(t, srv, "list_tags", map[string]any{"type": "resource"}); isErr {
		t.Fatalf("list_tags resource: %q", text)
	}

	// delete removes it everywhere.
	deleted, isErr, _ := toolCall(t, srv, "delete", map[string]any{"id": "r_1"})
	if isErr || !strings.Contains(deleted, "deleted") {
		t.Fatalf("delete: isErr=%v %q", isErr, deleted)
	}
	text, isErr, _ = toolCall(t, srv, "get", map[string]any{"id": "r_1"})
	if !isErr {
		t.Fatalf("get after delete: %q", text)
	}
	text, isErr, _ = toolCall(t, srv, "search", map[string]any{"query": "pricing toggle"})
	if isErr || !strings.Contains(text, "[]") {
		t.Fatalf("search after delete: %q", text)
	}
}

func TestAddAssetSources(t *testing.T) {
	srv, s := testServer(t)

	// A file on this host.
	dir := t.TempDir()
	clipPath := filepath.Join(dir, "clip.mp4")
	clip := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, make([]byte, 16)...)
	if err := os.WriteFile(clipPath, clip, 0o644); err != nil {
		t.Fatal(err)
	}
	added, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Peel", "description": "d",
		"assets": []map[string]any{{"kind": "clip", "path": clipPath}},
	})
	if isErr {
		t.Fatalf("add with path: %s", added)
	}

	// A URL: point the server's fetch at a local file server instead of the
	// network (same code path as httpFetch).
	s.fetch = func(ctx context.Context, url string) ([]byte, error) {
		if !strings.HasPrefix(url, "http://127.0.0.1") {
			return nil, fmt.Errorf("test only fetches local urls")
		}
		return os.ReadFile(clipPath)
	}
	added, isErr, _ = toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Peel2", "description": "d",
		"assets": []map[string]any{{"kind": "clip", "url": srv.URL + "/clip.mp4"}},
	})
	if isErr {
		t.Fatalf("add with url: %s", added)
	}

	// Files of any size are accepted.
	bigPath := filepath.Join(dir, "big.png")
	big := append(append([]byte{}, png1x1...), make([]byte, 6<<20)...)
	if err := os.WriteFile(bigPath, big, 0o644); err != nil {
		t.Fatal(err)
	}
	added, isErr, _ = toolCall(t, srv, "add", map[string]any{
		"type": "identity", "title": "Big", "description": "d",
		"assets": []map[string]any{{"kind": "image", "path": bigPath}},
	})
	if isErr {
		t.Fatalf("add 6 MB file: %s", added)
	}

	// An animation with only an image is accepted too.
	added, isErr, _ = toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Still", "description": "d",
		"assets": []map[string]any{{"kind": "image", "base64": base64.StdEncoding.EncodeToString(png1x1)}},
	})
	if isErr {
		t.Fatalf("animation with only an image: %s", added)
	}

	// An asset with two sources is rejected.
	msg, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Bad2", "description": "d",
		"assets": []map[string]any{{"kind": "image", "path": clipPath, "base64": "AAAA"}},
	})
	if !isErr || !strings.Contains(msg, "exactly one of path, url or base64") {
		t.Fatalf("two sources: isErr=%v %q", isErr, msg)
	}
}

func TestPatchAttachesAndRemovesAssets(t *testing.T) {
	srv, _ := testServer(t)
	clip := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, make([]byte, 16)...)

	added, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Peel", "description": "d",
		"assets": []map[string]any{{"kind": "clip", "base64": base64.StdEncoding.EncodeToString(clip)}},
	})
	if isErr {
		t.Fatalf("add: %s", added)
	}

	// patch attaches a demo to the reference that already exists.
	msg, isErr, _ := toolCall(t, srv, "patch", map[string]any{"id": "r_1", "add_assets": []map[string]any{
		{"kind": "demo", "base64": base64.StdEncoding.EncodeToString([]byte("<p>v1</p>"))},
	}})
	if isErr || !strings.Contains(msg, `"id":"r_1"`) || !strings.Contains(msg, `"kind":"demo"`) {
		t.Fatalf("patch with demo: isErr=%v %q", isErr, msg)
	}
	if strings.Contains(msg, "demo_html") {
		t.Errorf("patch must not inline the demo source: %q", msg)
	}
	got := refDetail(t, srv, "r_1")
	if got["demo_html"] != "<p>v1</p>" || got["demo_url"] == "" {
		t.Fatalf("demo after update: %v %v", got["demo_html"], got["demo_url"])
	}
	if assetIDOf(t, got, "clip") == "" {
		t.Fatal("clip lost when the demo was attached")
	}

	// A second demo is appended. get shows the first one; the assets list
	// carries both.
	_, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_1", "add_assets": []map[string]any{
		{"kind": "demo", "base64": base64.StdEncoding.EncodeToString([]byte("<p>v2</p>"))},
	}})
	if isErr {
		t.Fatal("adding a second demo was rejected")
	}
	got = refDetail(t, srv, "r_1")
	if got["demo_html"] != "<p>v1</p>" {
		t.Errorf("demo_html = %v, want the first demo", got["demo_html"])
	}
	var demoIDs []string
	for _, a := range got["assets"].([]any) {
		m := a.(map[string]any)
		if m["kind"] == "demo" {
			demoIDs = append(demoIDs, m["id"].(string))
		}
	}
	if len(demoIDs) != 2 {
		t.Fatalf("demo assets = %d", len(demoIDs))
	}

	// remove_assets drops the clip while the demos remain.
	clipID := assetIDOf(t, got, "clip")
	if clipID == "" {
		t.Fatal("no clip id")
	}
	_, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_1", "remove_assets": []string{clipID}})
	if isErr {
		t.Fatal("removing the clip was rejected")
	}
	got = refDetail(t, srv, "r_1")
	if assetIDOf(t, got, "clip") != "" {
		t.Error("clip still listed")
	}

	// An animation may lose its last media.
	_, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_1", "remove_assets": demoIDs})
	if isErr {
		t.Fatal("removing the last demos was rejected")
	}
	got = refDetail(t, srv, "r_1")
	if n := len(got["assets"].([]any)); n != 0 {
		t.Errorf("assets left = %d", n)
	}

	// An asset id that is not on the reference is rejected.
	bare, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Bare", "description": "d",
		"assets": []map[string]any{{"kind": "image", "base64": base64.StdEncoding.EncodeToString(png1x1)}},
	})
	if isErr {
		t.Fatalf("add bare: %s", bare)
	}
	msg, isErr, _ = toolCall(t, srv, "patch", map[string]any{"id": "r_2", "remove_assets": []string{"a_999"}})
	if !isErr || !strings.Contains(msg, "not on this reference") {
		t.Fatalf("foreign asset id: isErr=%v %q", isErr, msg)
	}
}

func refDetail(t *testing.T, srv *httptest.Server, id string) map[string]any {
	t.Helper()
	text, isErr, _ := toolCall(t, srv, "get", map[string]any{"id": id})
	if isErr {
		t.Fatalf("get %s: %s", id, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("get %s json: %v", id, err)
	}
	return out
}

func assetIDOf(t *testing.T, got map[string]any, kind string) string {
	t.Helper()
	assets, _ := got["assets"].([]any)
	for _, a := range assets {
		m, _ := a.(map[string]any)
		if m["kind"] == kind {
			id, _ := m["id"].(string)
			return id
		}
	}
	return ""
}

func TestNotificationsAndUnknowns(t *testing.T) {
	srv, _ := testServer(t)

	body := map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}
	raw, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+"/mcp", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Errorf("notification status = %d", resp.StatusCode)
	}

	_, rerr := call(t, srv, "no/such/method", nil)
	if rerr == nil || rerr["code"] != float64(-32601) {
		t.Errorf("unknown method: %v", rerr)
	}
	_, rerr = call(t, srv, "tools/call", map[string]any{"name": "nope"})
	if rerr == nil || rerr["code"] != float64(-32602) {
		t.Errorf("unknown tool: %v", rerr)
	}

	resp, err = http.Get(srv.URL + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp = %d", resp.StatusCode)
	}
}

func TestBrowserCrossSiteRequestsAreRefused(t *testing.T) {
	srv, _ := testServer(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_tags"}}`
	post := func(contentType, origin string) int {
		req, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := post("text/plain", "http://evil.example"); got != http.StatusUnsupportedMediaType {
		t.Errorf("simple cross-site POST: got %d, want 415", got)
	}
	if got := post("application/json", "http://evil.example"); got != http.StatusForbidden {
		t.Errorf("cross-origin JSON POST: got %d, want 403", got)
	}
	if got := post("application/json; charset=utf-8", srv.URL); got != http.StatusOK {
		t.Errorf("same-origin POST: got %d, want 200", got)
	}
	if got := post("application/json", ""); got != http.StatusOK {
		t.Errorf("agent POST without Origin: got %d, want 200", got)
	}
}

func TestPathAssetErrorHidesThePath(t *testing.T) {
	srv, _ := testServer(t)
	text, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "t", "description": "d", "behavior": "b",
		"assets": []map[string]any{{"kind": "image", "path": "/nonexistent/dir/secret.png"}},
	})
	if !isErr || strings.Contains(text, "/nonexistent") {
		t.Fatalf("isError=%v text=%q", isErr, text)
	}
}

func TestPatchMergesTagsAndSetsNote(t *testing.T) {
	srv, _ := testServer(t)
	toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Card", "description": "d", "tags": []string{"card", "hero"},
	})

	text, isErr, _ := toolCall(t, srv, "patch", map[string]any{
		"id": "r_1", "add_tags": []string{"pricing"}, "remove_tags": []string{"hero", "not-there"},
		"note": "for the landing page",
	})
	if isErr {
		t.Fatalf("patch: %s", text)
	}
	got := refDetail(t, srv, "r_1")
	tags, _ := got["tags"].([]any)
	if len(tags) != 2 || tags[0] != "card" || tags[1] != "pricing" {
		t.Errorf("tags = %v, want the old ones kept and merged", tags)
	}
	if got["note"] != "for the landing page" {
		t.Errorf("note = %v", got["note"])
	}

	// A whole-list tags field is not part of the tool: it is ignored, never a replace.
	toolCall(t, srv, "patch", map[string]any{"id": "r_1", "tags": []string{"x"}})
	if tags, _ := refDetail(t, srv, "r_1")["tags"].([]any); len(tags) != 2 {
		t.Errorf("tags replaced through patch: %v", tags)
	}
}

func TestAddRefusesADuplicateSource(t *testing.T) {
	srv, _ := testServer(t)
	toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Pricing toggle", "description": "d",
		"source_url": "https://x.com/ada/status/1",
	})

	text, isErr, _ := toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Again", "description": "d",
		"source_url": "https://twitter.com/ada/status/1?s=20",
	})
	if !isErr {
		t.Fatalf("duplicate add succeeded: %q", text)
	}
	for _, want := range []string{"Source already saved", `r_1 (component) "Pricing toggle"`, "patch", "allow_duplicate"} {
		if !strings.Contains(text, want) {
			t.Errorf("duplicate error missing %q: %q", want, text)
		}
	}
	if text, isErr, _ := toolCall(t, srv, "search", map[string]any{"query": "again"}); isErr || strings.Contains(text, "Again") {
		t.Errorf("the refused add was saved: %q", text)
	}

	text, isErr, _ = toolCall(t, srv, "add", map[string]any{
		"type": "animation", "title": "Another piece", "description": "d",
		"source_url": "https://x.com/ada/status/1", "allow_duplicate": true,
	})
	if isErr || !strings.Contains(text, "r_2") {
		t.Errorf("allow_duplicate: isErr=%v %q", isErr, text)
	}
}

func toolJSON(t *testing.T, srv *httptest.Server, name string, args map[string]any) map[string]any {
	t.Helper()
	text, isErr, _ := toolCall(t, srv, name, args)
	if isErr {
		t.Fatalf("%s: %s", name, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s json %q: %v", name, text, err)
	}
	return out
}

func TestInboxToolsCycle(t *testing.T) {
	srv, mcpSrv := testServer(t)
	toolCall(t, srv, "add", map[string]any{
		"type": "component", "title": "Saved", "description": "d", "source_url": "https://x.com/ada/status/9",
	})

	item := toolJSON(t, srv, "inbox_add", map[string]any{"url": "https://twitter.com/ada/status/9?s=20", "note": "check it"})
	if item["id"] != "i_1" || item["status"] != "pending" || item["note"] != "check it" {
		t.Fatalf("inbox_add = %v", item)
	}
	if refs, _ := item["existing_refs"].([]any); len(refs) != 1 {
		t.Errorf("existing_refs = %v", item["existing_refs"])
	}
	if text, isErr, _ := toolCall(t, srv, "inbox_add", map[string]any{"url": "not a url"}); !isErr {
		t.Errorf("inbox_add of a bad url: %q", text)
	}

	list := toolJSON(t, srv, "inbox_list", map[string]any{})
	if items, _ := list["items"].([]any); len(items) != 1 {
		t.Errorf("inbox_list = %v", list)
	}
	if counts, _ := list["counts"].(map[string]any); counts["pending"] != float64(1) || counts["done"] != float64(0) {
		t.Errorf("counts = %v", list["counts"])
	}

	claimed := toolJSON(t, srv, "inbox_claim", map[string]any{})
	if claimed["id"] != "i_1" || claimed["status"] != "processing" {
		t.Fatalf("inbox_claim = %v", claimed)
	}
	// Nothing left: a plain result, not an error.
	text, isErr, _ := toolCall(t, srv, "inbox_claim", map[string]any{})
	if isErr || !strings.Contains(text, "inbox empty") {
		t.Errorf("empty claim: isErr=%v %q", isErr, text)
	}

	asked := toolJSON(t, srv, "inbox_resolve", map[string]any{"id": "i_1", "status": "needs_input", "question": "Page or parts?"})
	if asked["status"] != "needs_input" || asked["question"] != "Page or parts?" {
		t.Fatalf("needs_input = %v", asked)
	}
	// Missing pieces are refused with a message that says what to add.
	if text, isErr, _ := toolCall(t, srv, "inbox_resolve", map[string]any{"id": "i_1", "status": "done"}); !isErr {
		t.Errorf("resolve of an unclaimed item: %q", text)
	}

	// The owner answers through the store (the JSON API in production).
	answer := "parts"
	if _, err := mcpSrv.store.PatchInbox(context.Background(), 1, store.InboxPatch{Answer: &answer}); err != nil {
		t.Fatal(err)
	}
	again := toolJSON(t, srv, "inbox_claim", map[string]any{"id": "i_1"})
	if again["answer"] != "parts" || again["question"] != "Page or parts?" {
		t.Errorf("reclaim keeps question and answer: %v", again)
	}
	done := toolJSON(t, srv, "inbox_resolve", map[string]any{"id": "i_1", "status": "done", "ref_ids": []string{"r_1"}})
	if done["status"] != "done" || len(done["ref_ids"].([]any)) != 1 {
		t.Errorf("done = %v", done)
	}
	if text, isErr, _ := toolCall(t, srv, "inbox_resolve", map[string]any{"id": "i_1", "status": "done", "message": "x"}); !isErr {
		t.Errorf("resolve of a done item: %q", text)
	}
}
