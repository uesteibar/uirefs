package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/uesteibar/uirefs/internal/store"
)

// send issues a request with a JSON body unless contentType says otherwise.
func send(t *testing.T, method, url, contentType, body string, headers ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

const jsonType = "application/json"

func TestPatchReference(t *testing.T) {
	srv, st := testServer(t)
	r := addRef(t, st, store.NewReference{Type: store.TypeComponent, Title: "Card", Description: "d",
		Behavior: "b", Tags: []string{"a", "b"}})
	url := srv.URL + "/api/references/" + refID(r.ID)

	status, body := send(t, "PATCH", url, jsonType, `{"title":"Card 2","note":"for the landing","tags":["x","y"]}`)
	if status != 200 {
		t.Fatalf("patch: %d %s", status, body)
	}
	got := getJSON(t, url, 200)
	if got["title"] != "Card 2" || got["note"] != "for the landing" || got["description"] != "d" || got["behavior"] != "b" {
		t.Errorf("detail = %v", got)
	}
	tags, _ := got["tags"].([]any)
	if len(tags) != 2 || tags[0] != "x" || tags[1] != "y" {
		t.Errorf("tags are the full list the UI sent: %v", tags)
	}
	if _, ok := getJSON(t, srv.URL+"/api/references", 200)["items"].([]any)[0].(map[string]any)["note"]; ok {
		t.Error("the list item must not carry the note")
	}

	for name, c := range map[string]struct {
		url, body string
		want      int
	}{
		"empty title":   {url, `{"title":"  "}`, 400},
		"unknown field": {url, `{"type":"site"}`, 400},
		"bad json":      {url, `{`, 400},
		"missing":       {srv.URL + "/api/references/r_999", `{"note":"x"}`, 404},
	} {
		if status, body := send(t, "PATCH", c.url, jsonType, c.body); status != c.want {
			t.Errorf("%s: %d %s, want %d", name, status, body, c.want)
		}
	}
	if got := getJSON(t, url, 200); got["title"] != "Card 2" {
		t.Errorf("a refused patch changed the reference: %v", got["title"])
	}
}

func TestWriteGuard(t *testing.T) {
	srv, st := testServer(t)
	r := addRef(t, st, store.NewReference{Type: store.TypeComponent, Title: "Card", Description: "d"})
	url := srv.URL + "/api/references/" + refID(r.ID)

	// A page on another origin cannot write, whatever the content type.
	for _, origin := range []string{"https://evil.example", "null", "http://127.0.0.1:1"} {
		if status, _ := send(t, "PATCH", url, jsonType, `{"title":"hacked"}`, "Origin", origin); status != 403 {
			t.Errorf("PATCH from %s = %d, want 403", origin, status)
		}
	}
	if status, _ := send(t, "DELETE", url, "", "", "Origin", "https://evil.example"); status != 403 {
		t.Errorf("cross-origin DELETE = %d, want 403", status)
	}
	got, err := st.Get(context.Background(), r.ID)
	if err != nil || got.Title != "Card" {
		t.Fatalf("a refused request changed or deleted the reference: %v %v", got, err)
	}

	// A form post (text/plain, urlencoded) is refused, with or without Origin.
	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data", ""} {
		if status, _ := send(t, "PATCH", url, ct, `{"title":"x"}`); status != 415 {
			t.Errorf("PATCH as %q = %d, want 415", ct, status)
		}
	}
	if got, err := st.Get(context.Background(), r.ID); err != nil || got.Title != "Card" {
		t.Errorf("a refused PATCH changed the reference: %v %v", got, err)
	}

	// The page's own origin, a charset parameter and no Origin at all pass.
	if status, body := send(t, "PATCH", url, "application/json; charset=utf-8", `{"note":"ok"}`, "Origin", srv.URL); status != 200 {
		t.Errorf("same-origin PATCH = %d %s", status, body)
	}
	// DELETE without a body needs no content type.
	if status, _ := send(t, "DELETE", url, "", ""); status != 204 {
		t.Errorf("DELETE = %d, want 204", status)
	}
	// Reads are not guarded.
	if status, _ := send(t, "GET", srv.URL+"/api/tags", "", "", "Origin", "https://evil.example"); status != 200 {
		t.Errorf("GET = %d", status)
	}
}

func TestDemoControllerIsInjected(t *testing.T) {
	srv, st := testServer(t)
	original := "<!doctype html><html><head><title>t</title><script>boot()</script></head><body>x</body></html>"
	r := addRef(t, st, store.NewReference{Type: store.TypeAnimation, Title: "T", Description: "d",
		Assets: []store.AssetInput{{Kind: store.KindDemo, Data: []byte(original)}}})
	url := srv.URL + "/demo/" + assetID(r.Assets[0].ID)

	get := func(u string) (string, http.Header) {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), resp.Header
	}

	body, header := get(url)
	inject := strings.Index(body, "<script>window.__controller = 1;</script>")
	if inject < 0 || inject > strings.Index(body, "boot()") {
		t.Fatalf("the controller must run before the demo's scripts: %q", body)
	}
	if !strings.Contains(header.Get("Content-Security-Policy"), "sandbox") {
		t.Error("the sandbox policy must stay")
	}
	if raw, _ := get(url + "?raw=1"); raw != original {
		t.Errorf("raw=1 must serve the stored bytes: %q", raw)
	}

	// The stored file is untouched.
	_, file, err := st.OpenAsset(context.Background(), r.Assets[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if stored, _ := io.ReadAll(file); !bytes.Equal(stored, []byte(original)) {
		t.Errorf("stored demo changed: %q", stored)
	}
}

func TestInjectController(t *testing.T) {
	const c = "<script>C</script>"
	cases := []struct{ name, in, want string }{
		{"head", "<html><head><title>t</title></head>", "<html><head>" + c + "<title>t</title></head>"},
		{"head with attributes, upper case", "<HTML><HEAD lang=x><script>a</script>", "<HTML><HEAD lang=x>" + c + "<script>a</script>"},
		{"header is not head", "<html><header>h</header>", "<html>" + c + "<header>h</header>"},
		{"no head", "<!doctype html><html lang=en><body>b</body>", "<!doctype html><html lang=en>" + c + "<body>b</body>"},
		{"doctype only", "<!DOCTYPE html>\n<p>x</p>", "<!DOCTYPE html>" + c + "\n<p>x</p>"},
		{"fragment", "<p>x</p><script>a</script>", c + "<p>x</p><script>a</script>"},
		{"empty", "", c},
	}
	for _, tc := range cases {
		if got := string(injectController([]byte(tc.in), []byte("C"))); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}
