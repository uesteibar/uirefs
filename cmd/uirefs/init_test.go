package main

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uesteibar/uirefs/internal/guide"
	"github.com/uesteibar/uirefs/internal/mcp"
	"github.com/uesteibar/uirefs/internal/store"
)

// fakeCmd stands in for the programs init runs. handle answers a call; every
// call is recorded as "name arg arg".
type fakeCmd struct {
	onPath []string
	calls  []string
	handle func(name string, args []string, stdin string) (string, error)
}

func (f *fakeCmd) LookPath(file string) (string, error) {
	for _, p := range f.onPath {
		if p == file {
			return "/fake/" + file, nil
		}
	}
	return "", errors.New("not found")
}

func (f *fakeCmd) Run(_ context.Context, stdin, name string, args ...string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.handle == nil {
		return "", nil
	}
	return f.handle(name, args, stdin)
}

func (f *fakeCmd) called(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func testEnv(t *testing.T, cmd commander, tty, yes bool) *initEnv {
	t.Helper()
	home := t.TempDir()
	return &initEnv{
		opts:   initOpts{yes: yes},
		cmd:    cmd,
		client: &http.Client{},
		getenv: func(k string) string {
			return map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")}[k]
		},
		goos:    "linux",
		exe:     "/fake/bin/uirefs",
		version: "test",
		skills:  []string{"uirefs", "ui-reference-search"},
		in:      bufio.NewReader(strings.NewReader("")),
		tty:     tty,
		out:     io.Discard,
	}
}

func TestResolveSettingsPrecedence(t *testing.T) {
	defaults := settings{Data: "/default", Port: 4880}
	cfg := settings{Data: "/config", Port: 5000, PublicURL: "https://config.example"}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	flagData, flagPort := "/flag", 6000

	tests := []struct {
		name  string
		flags overrides
		env   map[string]string
		cfg   settings
		want  settings
	}{
		{"defaults only", overrides{}, nil, settings{}, defaults},
		{"config over default", overrides{}, nil, cfg, settings{Data: "/config", Port: 5000, PublicURL: "https://config.example"}},
		{"env over config", overrides{}, map[string]string{envData: "/env", envPort: "5500", envPublicURL: "https://env.example"}, cfg,
			settings{Data: "/env", Port: 5500, PublicURL: "https://env.example"}},
		{"flag over env", overrides{Data: &flagData, Port: &flagPort}, map[string]string{envData: "/env", envPort: "5500"}, cfg,
			settings{Data: "/flag", Port: 6000, PublicURL: "https://config.example"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveSettings(tc.flags, env(tc.env), tc.cfg, defaults)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}

	if _, err := resolveSettings(overrides{}, env(map[string]string{envPort: "http"}), settings{}, defaults); err == nil {
		t.Fatal("a port that is not a number must be an error")
	}
}

func TestRenderUnitEscapesAndCarriesGuardSettings(t *testing.T) {
	spec := serviceSpec{
		Name:       "uirefs",
		Bin:        `/home/me/my apps/$bin/uirefs`,
		BuildID:    "v1, binary abc",
		PublicURL:  `https://refs.example.com/100%"x`,
		EmbedURL:   "http://127.0.0.1:11434/v1/embeddings",
		EmbedModel: "nomic-embed-text",
	}
	unit, err := renderUnit(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`ExecStart="/home/me/my apps/$$bin/uirefs" serve`,
		`Environment="UIREFS_PUBLIC_URL=https://refs.example.com/100%%\"x"`,
		`Environment="UIREFS_EMBED_URL=http://127.0.0.1:11434/v1/embeddings"`,
		`Environment="UIREFS_EMBED_MODEL=nomic-embed-text"`,
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit lacks %s:\n%s", want, unit)
		}
	}
	if _, err := renderUnit(serviceSpec{Name: "uirefs", Bin: "/b", PublicURL: "https://x\nExecStart=/bin/evil"}); err == nil {
		t.Fatal("a newline in a setting must be refused, it would inject a unit line")
	}
}

func TestRenderPlistRoundTripsSpecialCharacters(t *testing.T) {
	spec := serviceSpec{
		Name:      "dev.uirefs",
		Bin:       "/Users/me/Apps & Tools/uirefs",
		DataDir:   "/Users/me/data",
		PublicURL: "https://refs.example.com/?a=1&b=<2>",
		EmbedURL:  "http://127.0.0.1:11434/v1/embeddings",
	}
	plist, err := renderPlist(spec)
	if err != nil {
		t.Fatal(err)
	}
	// Reading it back with an XML parser shows the strings arrive unharmed.
	var strs []string
	dec := xml.NewDecoder(strings.NewReader(plist))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if s, ok := tok.(xml.StartElement); ok && s.Name.Local == "string" {
			var v string
			dec.DecodeElement(&v, &s)
			strs = append(strs, v)
		}
	}
	got := strings.Join(strs, "|")
	for _, want := range []string{spec.Bin, spec.PublicURL, spec.EmbedURL, "serve"} {
		if !strings.Contains(got, want) {
			t.Errorf("plist strings %q lack %q", got, want)
		}
	}
}

// systemctl answers like a healthy manager: show-environment, enable and
// daemon-reload succeed; is-active says active once the unit was started.
func systemctlFake(active *bool) *fakeCmd {
	f := &fakeCmd{onPath: []string{"systemctl"}}
	f.handle = func(name string, args []string, _ string) (string, error) {
		if name == "systemctl" && len(args) > 1 {
			switch args[1] {
			case "is-active":
				if !*active {
					return "inactive", errors.New("exit 3")
				}
			case "restart":
				*active = true
			}
		}
		return "", nil
	}
	return f
}

func TestServiceInstallSecondRunChangesNothing(t *testing.T) {
	active := false
	cmd := systemctlFake(&active)
	e := testEnv(t, cmd, false, true)
	mgr, err := newServiceManager("linux", cmd, e.getenv, false)
	if err != nil {
		t.Fatal(err)
	}
	spec := serviceSpec{Name: "uirefs-test", Bin: "/fake/bin/uirefs", BuildID: "v1, binary aaa", PublicURL: "https://refs.example.com"}

	first, err := mgr.Install(spec)
	if err != nil || !first.Changed || !first.Restarted {
		t.Fatalf("first run: %+v, %v", first, err)
	}
	cmd.calls = nil
	second, err := mgr.Install(spec)
	if err != nil || second.Changed || second.Restarted {
		t.Fatalf("second run must change nothing: %+v, %v", second, err)
	}
	if cmd.called("systemctl --user restart") {
		t.Fatal("second run restarted the service")
	}

	spec.BuildID = "v2, binary bbb" // an updated binary
	third, err := mgr.Install(spec)
	if err != nil || !third.Changed || !third.Restarted {
		t.Fatalf("a new binary must restart the service: %+v, %v", third, err)
	}
}

// claudeFake keeps one uirefs entry like `claude mcp` does.
func claudeFake(entry *string) *fakeCmd {
	f := &fakeCmd{onPath: []string{"claude", "npx"}}
	f.handle = func(name string, args []string, _ string) (string, error) {
		if name != "claude" || len(args) < 2 {
			return "", nil
		}
		switch args[1] {
		case "get":
			if *entry == "" {
				return "", errors.New("no such server")
			}
			return "uirefs:\n  Type: http\n  URL: " + *entry + "\n", nil
		case "add":
			*entry = args[len(args)-1]
		case "remove":
			*entry = ""
		}
		return "", nil
	}
	return f
}

func TestRegisterClientsWithoutTerminalOrYesRegistersNothing(t *testing.T) {
	entry := ""
	cmd := claudeFake(&entry)
	e := testEnv(t, cmd, false, false)

	results := e.registerClients("http://127.0.0.1:4880/mcp")
	skills := e.installSkills(results)

	if cmd.called("claude mcp add") || entry != "" {
		t.Fatal("an MCP client was registered without a terminal and without --yes")
	}
	if cmd.called("npx") || skills != nil {
		t.Fatal("skills were installed without a terminal and without --yes")
	}
	if len(results) != 1 || results[0].State != clientSkipped {
		t.Fatalf("results: %+v", results)
	}
}

func TestRegisterClientsIsIdempotentAndKeepsOtherURLs(t *testing.T) {
	const url = "http://127.0.0.1:4880/mcp"
	entry := ""
	cmd := claudeFake(&entry)
	e := testEnv(t, cmd, false, true)

	if r := e.registerClients(url); r[0].State != clientAdded || entry != url {
		t.Fatalf("first run: %+v, entry %q", r, entry)
	}
	cmd.calls = nil
	if r := e.registerClients(url); r[0].State != clientUnchanged || cmd.called("claude mcp add") {
		t.Fatalf("second run must be unchanged: %+v, calls %v", r, cmd.calls)
	}

	const other = "https://refs.example.com/mcp"
	if r := e.registerClients(other); r[0].State != clientSkipped || entry != url {
		t.Fatalf("an entry with another URL must be kept without --force: %+v, entry %q", r, entry)
	}
	e.opts.force = true
	if r := e.registerClients(other); r[0].State != clientReplaced || entry != other {
		t.Fatalf("--force must replace it: %+v, entry %q", r, entry)
	}
}

func TestHasURLMatchesWholeURL(t *testing.T) {
	if hasURL("URL: http://127.0.0.1:48800/mcp", "http://127.0.0.1:4880/mcp") {
		t.Fatal("another port matched")
	}
	if !hasURL("URL: http://127.0.0.1:4880/mcp\n", "http://127.0.0.1:4880/mcp") {
		t.Fatal("the same URL did not match")
	}
}

func TestDetectOllamaPicksAnEmbeddingModel(t *testing.T) {
	serve := func(body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/tags" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	tests := []struct {
		name, body string
		want       ollamaState
	}{
		{"preferred model wins", `{"models":[{"name":"llama3:8b"},{"name":"snowflake-arctic-embed:latest"},{"name":"nomic-embed-text:latest"}]}`,
			ollamaState{Reachable: true, Model: "nomic-embed-text:latest"}},
		{"any embed model", `{"models":[{"name":"llama3:8b"},{"name":"bge-embed-large"}]}`,
			ollamaState{Reachable: true, Model: "bge-embed-large"}},
		{"running without an embedding model", `{"models":[{"name":"llama3:8b"}]}`, ollamaState{Reachable: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectOllama(http.DefaultClient, serve(tc.body)); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := detectOllama(http.DefaultClient, "http://127.0.0.1:1"); got.Reachable {
		t.Fatal("nothing listens there")
	}
}

func TestSmokeTestAgainstTheRealMCPServer(t *testing.T) {
	st, err := store.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mux := http.NewServeMux()
	mcp.New(st, guide.Markdown, "test").Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	n, err := smokeTest(http.DefaultClient, srv.URL+"/mcp")
	if err != nil || n == 0 {
		t.Fatalf("smoke test: %d tools, %v", n, err)
	}

	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	if _, err := smokeTest(http.DefaultClient, other.URL+"/mcp"); err == nil {
		t.Fatal("a server that is not uirefs must fail the smoke test")
	}
}

func TestUninstallKeepsDataAndRefusesAForeignDirectory(t *testing.T) {
	e := testEnv(t, &fakeCmd{}, false, true)

	foreign := t.TempDir()
	os.WriteFile(filepath.Join(foreign, "notes.txt"), []byte("mine"), 0o644)
	if code := e.purgeData(foreign); code == 0 {
		t.Fatal("a directory without uirefs.db must not be deleted")
	}
	if _, err := os.Stat(filepath.Join(foreign, "notes.txt")); err != nil {
		t.Fatal("the foreign directory was touched")
	}

	data := t.TempDir()
	os.WriteFile(filepath.Join(data, dataDirMarker), nil, 0o644)
	if code := e.purgeData(data); code != 0 {
		t.Fatalf("purge failed with code %d", code)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("the data directory is still there")
	}
}
