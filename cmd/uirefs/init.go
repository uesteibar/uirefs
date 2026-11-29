package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/uesteibar/uirefs"
)

const initUsage = `usage: uirefs init [options]

Sets up uirefs: settings, the user service, MCP clients, skills, semantic
search. Run it again to change a setting; a second run changes nothing else.

  --yes, -y           accept every default, never ask
  --dry-run           print what would change and change nothing
  --json              print a machine-readable summary on stdout
  --port N            port on 127.0.0.1 (default 4880)
  --data DIR          data directory (default ~/.local/share/uirefs)
  --public-url URL    URL agents use, for example a private HTTPS name
  --no-service        do not install or start the user service
  --no-mcp            do not register the MCP server in any client
  --no-skills         do not install the skills
  --mcp LIST          only these clients: claude,codex,hermes,pi
  --force             replace a uirefs MCP entry that points elsewhere

Without a terminal and without --yes, no MCP client is registered and no
skill is installed. Environment: UIREFS_UNIT, UIREFS_CONFIG, UIREFS_DATA,
UIREFS_PORT, UIREFS_PUBLIC_URL, UIREFS_EMBED_URL, HERMES_PROFILE.
`

const (
	healthWait      = 15 * time.Second
	skillsRepo      = "uesteibar/uirefs"
	skillsTimeout   = 5 * time.Minute
	reindexTimeout  = 15 * time.Minute
	maxAskAttempts  = 3
	clearValueInput = "-"
)

type initOpts struct {
	yes, dry, json            bool
	noService, noMCP, noSkill bool
	force                     bool
	mcpList                   string
	flagValues                overrides
}

// step statuses.
const (
	stOK        = "ok"
	stChanged   = "changed"
	stUnchanged = "unchanged"
	stSkipped   = "skipped"
	stWarn      = "warn"
	stFail      = "fail"
)

type step struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type initSummary struct {
	OK       bool           `json:"ok"`
	DryRun   bool           `json:"dry_run,omitempty"`
	Version  string         `json:"version"`
	Binary   string         `json:"binary"`
	Config   string         `json:"config"`
	Data     string         `json:"data"`
	Port     int            `json:"port"`
	WebURL   string         `json:"web_url"`
	MCPURL   string         `json:"mcp_url"`
	SetupURL string         `json:"setup_url"`
	Search   string         `json:"search"`
	Clients  []clientResult `json:"clients"`
	Skills   []string       `json:"skills,omitempty"`
	Steps    []step         `json:"steps"`
}

type initEnv struct {
	opts    initOpts
	cmd     commander
	client  *http.Client
	getenv  func(string) string
	goos    string
	exe     string
	version string
	skills  []string
	in      *bufio.Reader
	tty     bool
	out     io.Writer // human lines: stdout, or stderr with --json
	steps   []step
}

func initCmd(args []string) (int, error) {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o initOpts
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.yes, "y", false, "")
	fs.BoolVar(&o.dry, "dry-run", false, "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.noService, "no-service", false, "")
	fs.BoolVar(&o.noMCP, "no-mcp", false, "")
	fs.BoolVar(&o.noSkill, "no-skills", false, "")
	fs.BoolVar(&o.force, "force", false, "")
	fs.StringVar(&o.mcpList, "mcp", "", "")
	fs.Int("port", defaultPort, "")
	fs.String("data", "", "")
	fs.String("public-url", "", "")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Print(initUsage)
			return 0, nil
		}
		return 2, fmt.Errorf("%v (try uirefs init --help)", err)
	}
	if fs.NArg() > 0 {
		return 2, fmt.Errorf("unexpected argument %q (try uirefs init --help)", fs.Arg(0))
	}
	o.flagValues = flagOverrides(fs)

	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return 1, fmt.Errorf("cannot find the installed binary: %w", err)
	}
	e := &initEnv{
		opts:    o,
		cmd:     osCommander{},
		client:  &http.Client{Timeout: 5 * time.Second},
		getenv:  os.Getenv,
		goos:    runtime.GOOS,
		exe:     exe,
		version: version,
		skills:  uirefs.SkillNames(),
		in:      bufio.NewReader(os.Stdin),
		tty:     isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd()),
		out:     os.Stdout,
	}
	if o.json {
		e.out = os.Stderr
	}
	code, summary := e.run()
	if o.json {
		b, _ := json.MarshalIndent(summary, "", "  ")
		fmt.Println(string(b))
	}
	return code, nil
}

// ---------- output ----------

var statusSymbol = map[string]string{
	stOK: "✓", stChanged: "✓", stUnchanged: "✓", stSkipped: "–", stWarn: "!", stFail: "✗",
}

// report prints one line for a step and keeps it for the JSON summary.
func (e *initEnv) report(name, status, detail, fix string) {
	switch status {
	case stChanged:
		detail += " (changed)"
	case stUnchanged:
		detail += " (unchanged)"
	}
	e.steps = append(e.steps, step{name, status, detail, fix})
	fmt.Fprintf(e.out, "  %s %-9s %s\n", statusSymbol[status], name, detail)
	if fix != "" {
		fmt.Fprintf(e.out, "    %s\n", fix)
	}
}

func (e *initEnv) tilde(p string) string {
	if home := e.getenv("HOME"); home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func (e *initEnv) expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(e.getenv("HOME"), strings.TrimPrefix(p, "~"))
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// ---------- questions ----------

// noAnswers is true when nobody can answer: no terminal and no --yes.
func (e *initEnv) noAnswers() bool { return !e.opts.yes && !e.tty }

func (e *initEnv) readLine() (string, bool) {
	line, err := e.in.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimSpace(line), true
}

// confirm asks a yes/no question. --yes answers with the default; without a
// terminal the answer is no.
func (e *initEnv) confirm(question string, def bool) bool {
	if e.opts.yes {
		return def
	}
	if !e.tty {
		return false
	}
	hint := "[Y/n]"
	if !def {
		hint = "[y/N]"
	}
	fmt.Fprintf(e.out, "  ? %s %s ", question, hint)
	line, ok := e.readLine()
	if !ok || line == "" {
		return def
	}
	switch strings.ToLower(line) {
	case "y", "yes":
		return true
	}
	return false
}

// ask reads a value with a default in brackets and validates it. "-" clears
// an optional value. After a few invalid answers the default is used.
func (e *initEnv) ask(question, def string, validate func(string) (string, error)) string {
	if e.opts.yes || !e.tty {
		return def
	}
	shown := def
	if shown == "" {
		shown = "none"
	}
	for i := 0; i < maxAskAttempts; i++ {
		fmt.Fprintf(e.out, "  ? %s [%s]: ", question, shown)
		line, ok := e.readLine()
		if !ok || line == "" {
			return def
		}
		if line == clearValueInput {
			return ""
		}
		v, err := validate(line)
		if err == nil {
			return v
		}
		fmt.Fprintf(e.out, "  ! %v\n", err)
	}
	return def
}

// ---------- the run ----------

func (e *initEnv) run() (int, initSummary) {
	sum := initSummary{Version: e.version, DryRun: e.opts.dry, Binary: e.exe}
	finish := func(code int) (int, initSummary) {
		sum.Steps = e.steps
		sum.OK = code == 0
		if sum.Clients == nil {
			sum.Clients = []clientResult{}
		}
		return code, sum
	}

	fmt.Fprintf(e.out, "uirefs init (%s)", e.version)
	if e.opts.dry {
		fmt.Fprint(e.out, " — dry run, nothing is changed")
	}
	fmt.Fprint(e.out, "\n\n")

	// 1. settings
	cfgPath := configPath(e.getenv)
	sum.Config = cfgPath
	prev, err := loadConfig(cfgPath)
	if err != nil {
		e.report("config", stFail, err.Error(), "fix or delete that file, then run uirefs init again")
		return finish(1)
	}
	set, err := resolveSettings(e.opts.flagValues, e.getenv, prev, settings{Data: defaultDataDir(e.getenv), Port: defaultPort})
	if err != nil {
		e.report("config", stFail, err.Error(), "")
		return finish(2)
	}
	set.Data = e.expand(e.ask("Data directory", e.tilde(e.expand(set.Data)), func(v string) (string, error) { return v, nil }))
	port := e.ask("Port", strconv.Itoa(set.Port), func(v string) (string, error) {
		p, err := parsePort(v)
		return strconv.Itoa(p), err
	})
	set.Port, _ = strconv.Atoi(port)
	if set.PublicURL, err = normalizePublicURL(set.PublicURL); err != nil {
		e.report("config", stFail, err.Error(), "")
		return finish(2)
	}
	set.PublicURL = e.ask("Public URL for agents, only if you expose uirefs on a private network", set.PublicURL, normalizePublicURL)
	sum.Data, sum.Port = set.Data, set.Port

	localWeb := "http://127.0.0.1:" + strconv.Itoa(set.Port)
	web, mcpURL := localWeb, localWeb+"/mcp"
	if set.PublicURL != "" {
		web, mcpURL = set.PublicURL, set.PublicURL+"/mcp"
	}
	sum.WebURL, sum.MCPURL, sum.SetupURL = web+"/", mcpURL, web+"/#/setup"

	if bin := filepath.Dir(e.exe); !pathHas(e.getenv("PATH"), bin) {
		e.report("binary", stWarn, e.tilde(e.exe)+" ("+e.version+")", e.tilde(bin)+" is not on PATH: add it to your shell profile to run `uirefs`")
	} else {
		e.report("binary", stOK, e.tilde(e.exe)+" ("+e.version+")", "")
	}

	// 5 (asked early, so the service starts once with the final settings)
	reindex := e.chooseSearch(&set, prev)
	sum.Search = "keyword"
	if set.EmbedURL != "" {
		sum.Search = "semantic"
	}

	changed, err := writeIfChanged(cfgPath, set.marshal(), 0o644, e.opts.dry)
	if err != nil {
		e.report("config", stFail, err.Error(), "")
		return finish(1)
	}
	status := stUnchanged
	if changed {
		status = stChanged
		if e.opts.dry {
			status = stOK
		}
	}
	e.report("config", status, e.tilde(cfgPath), "")
	if !e.opts.dry {
		if err := os.MkdirAll(set.Data, 0o755); err != nil {
			e.report("data", stFail, err.Error(), "")
			return finish(1)
		}
	}

	// 2. service
	serviceUp := e.installService(set)

	// health and doctor
	if !e.opts.dry {
		if !waitHealthy(e.client, localWeb, e.healthWait(serviceUp)) {
			e.report("health", stFail, localWeb+" does not answer", e.logHint())
			if !serviceUp {
				e.report("run", stWarn, "nothing is serving uirefs yet", "start it by hand: "+manualCommand(e.exe, set))
			}
			return finish(1)
		}
		e.report("health", stOK, localWeb+"/api/references answers", "")
		e.doctor(set)
	} else {
		e.report("health", stSkipped, "would wait for "+localWeb+" and run doctor", "")
	}

	// 3. MCP clients
	sum.Clients = e.registerClients(mcpURL)

	// 4. skills
	sum.Skills = e.installSkills(sum.Clients)

	// 5. reindex after enabling semantic search
	if reindex && !e.opts.dry {
		e.runReindex()
	}

	// 6. smoke test
	if e.opts.dry {
		e.report("smoke", stSkipped, "would call initialize, tools/list and guide over MCP", "")
	} else if n, err := smokeTest(e.client, localWeb+"/mcp"); err != nil {
		e.report("smoke", stFail, err.Error(), "see "+e.logHint())
		return finish(1)
	} else {
		e.report("smoke", stOK, fmt.Sprintf("MCP answers: initialize, tools/list (%d tools), guide", n), "")
	}

	// 7. final screen
	e.finalScreen(sum, set)
	return finish(0)
}

func pathHas(pathEnv, dir string) bool {
	for _, p := range filepath.SplitList(pathEnv) {
		if p != "" && filepath.Clean(p) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func (e *initEnv) healthWait(serviceUp bool) time.Duration {
	if serviceUp {
		return healthWait
	}
	return time.Second // nothing of ours was started: only see whether something already answers
}

func (e *initEnv) logHint() string {
	if e.goos == "darwin" {
		return "see the log: <data dir>/uirefs.log"
	}
	return "see the log: journalctl --user -u " + e.unitName() + " -n 30 --no-pager"
}

func (e *initEnv) unitName() string {
	if u := e.getenv(envUnit); u != "" {
		return u
	}
	return defaultUnit
}

func (e *initEnv) binaryID() string {
	sum := sha256.New()
	if f, err := os.Open(e.exe); err == nil {
		io.Copy(sum, f)
		f.Close()
	}
	return e.version + ", binary " + hex.EncodeToString(sum.Sum(nil))[:12]
}

// installService returns true when a service is installed and running.
func (e *initEnv) installService(set settings) bool {
	if e.opts.noService {
		e.report("service", stSkipped, "not installed (--no-service)", "run it by hand: "+manualCommand(e.exe, set))
		return false
	}
	mgr, err := newServiceManager(e.goos, e.cmd, e.getenv, e.opts.dry)
	if err != nil {
		e.report("service", stWarn, err.Error(), "run it by hand: "+manualCommand(e.exe, set))
		return false
	}
	spec := serviceSpec{
		Name:       e.unitName(),
		Bin:        e.exe,
		BuildID:    e.binaryID(),
		ConfigPath: e.getenv(envConfig),
		DataDir:    set.Data,
		PublicURL:  set.PublicURL,
		EmbedURL:   set.EmbedURL,
		EmbedModel: set.EmbedModel,
	}
	res, err := mgr.Install(spec)
	if err != nil {
		e.report("service", stFail, err.Error(), "")
		return false
	}
	detail := fmt.Sprintf("%s %s", res.Manager, spec.Name)
	switch {
	case e.opts.dry:
		e.report("service", stOK, "would write "+e.tilde(res.Path)+" and start "+spec.Name, "")
	case res.Changed || res.Restarted:
		e.report("service", stChanged, detail+", running", "")
	default:
		e.report("service", stUnchanged, detail+", running", "")
	}
	for _, n := range res.Notes {
		e.report("service", stWarn, n, "")
	}
	return true
}

type doctorReport struct {
	OK      bool           `json:"ok"`
	Results []doctorResult `json:"results"`
}

func (e *initEnv) doctor(set settings) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	out, _ := e.cmd.Run(ctx, "", e.exe, "doctor", "--data", set.Data, "--json")
	i := strings.Index(out, "{")
	var rep doctorReport
	if i < 0 || json.Unmarshal([]byte(out[i:]), &rep) != nil {
		e.report("doctor", stWarn, "no readable answer", "run: "+e.exe+" doctor --data "+set.Data)
		return
	}
	var parts, bad []string
	for _, r := range rep.Results {
		name := strings.ReplaceAll(r.Name, "_", " ")
		if r.OK {
			parts = append(parts, name+" "+r.Status)
		} else {
			bad = append(bad, name+": "+r.Status)
		}
	}
	if len(bad) > 0 {
		e.report("doctor", stWarn, strings.Join(bad, "; "), "run: "+e.exe+" doctor --data "+set.Data)
		return
	}
	e.report("doctor", stOK, strings.Join(parts, ", "), "")
}

// chooseSearch settles semantic search before the service starts. It returns
// true when the library has to be embedded again afterwards.
func (e *initEnv) chooseSearch(set *settings, prev settings) bool {
	if set.EmbedURL != "" {
		model := set.EmbedModel
		if model == "" {
			model = "default model"
		}
		e.report("search", stOK, "semantic, "+set.EmbedURL+" ("+model+")", "")
		return set.EmbedURL != prev.EmbedURL || set.EmbedModel != prev.EmbedModel
	}
	base := e.getenv(envOllamaURL)
	if base == "" {
		base = defaultOllamaURL
	}
	st := detectOllama(e.client, base)
	switch {
	case st.Model != "":
		q := fmt.Sprintf("Ollama has %s. Use it for semantic search?", st.Model)
		if e.noAnswers() {
			e.report("search", stSkipped, "keyword only; Ollama has "+st.Model, "use it with: uirefs init --yes")
			return false
		}
		if e.confirm(q, true) {
			set.EmbedURL = strings.TrimRight(base, "/") + ollamaEmbedPath
			set.EmbedModel = st.Model
			e.report("search", stOK, "semantic with Ollama "+st.Model, "")
			return true
		}
		e.report("search", stSkipped, "keyword only", "")
	case st.Reachable:
		e.report("search", stWarn, "keyword only: Ollama runs but has no embedding model",
			"run `ollama pull "+suggestedModel+"`, then uirefs init again")
	default:
		e.report("search", stSkipped, "keyword only",
			"for semantic search: install Ollama, run `ollama pull "+suggestedModel+"`, then uirefs init again")
	}
	return false
}

func (e *initEnv) runReindex() {
	ctx, cancel := context.WithTimeout(context.Background(), reindexTimeout)
	defer cancel()
	out, err := e.cmd.Run(ctx, "", e.exe, "reindex")
	if err != nil {
		e.report("reindex", stWarn, "could not embed the library: "+lastLine(out), "run: uirefs reindex")
		return
	}
	e.report("reindex", stOK, strings.TrimSpace(out), "")
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// registerClients registers the MCP server in the agent CLIs found on PATH.
func (e *initEnv) registerClients(mcpURL string) []clientResult {
	if e.opts.noMCP {
		e.report("mcp", stSkipped, "not registered (--no-mcp)", "")
		return nil
	}
	names := mcpClientNames
	if e.opts.mcpList != "" {
		names = strings.Split(e.opts.mcpList, ",")
	}
	var found []mcpClient
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if _, err := e.cmd.LookPath(n); err == nil {
			found = append(found, mcpClient{name: n, cmd: e.cmd, hermesProfile: e.getenv("HERMES_PROFILE")})
		}
	}
	if len(found) == 0 {
		e.report("mcp", stSkipped, "no agent CLI found on PATH ("+strings.Join(names, ", ")+")", "")
		return nil
	}

	var results []clientResult
	for _, c := range found {
		r := e.registerClient(c, mcpURL)
		results = append(results, r)
	}
	return results
}

func (e *initEnv) registerClient(c mcpClient, mcpURL string) clientResult {
	name := "mcp " + c.name
	if e.noAnswers() {
		e.report(name, stSkipped, "found, not registered: no terminal to ask", "register it with: uirefs init --yes")
		return clientResult{Name: c.name, State: clientSkipped, Detail: "no terminal"}
	}
	existing := c.show()
	replaced := false
	switch {
	case existing != "" && hasURL(existing, mcpURL):
		e.report(name, stUnchanged, mcpURL, "")
		return clientResult{Name: c.name, State: clientUnchanged}
	case existing != "":
		if !e.opts.force && !e.confirm(fmt.Sprintf("%s has a uirefs entry with another URL. Replace it with %s?", c.name, mcpURL), false) {
			e.report(name, stWarn, "has a uirefs entry with another URL, left as it is: "+firstLine(existing), "replace it with: uirefs init --force")
			return clientResult{Name: c.name, State: clientSkipped, Detail: "other URL"}
		}
		replaced = true
		if e.opts.dry {
			break
		}
		if err := c.remove(); err != nil {
			e.report(name, stFail, err.Error(), "")
			return clientResult{Name: c.name, State: clientFailed, Detail: err.Error()}
		}
	default:
		if !e.confirm(fmt.Sprintf("Register uirefs in %s?", c.name), true) {
			e.report(name, stSkipped, "not registered", "")
			return clientResult{Name: c.name, State: clientSkipped}
		}
	}
	if e.opts.dry {
		e.report(name, stOK, "would register "+mcpURL, "")
		return clientResult{Name: c.name, State: clientAdded}
	}
	if err := c.add(mcpURL); err != nil {
		e.report(name, stWarn, err.Error(), "register it by hand: "+c.manualAdd(mcpURL))
		return clientResult{Name: c.name, State: clientFailed, Detail: err.Error()}
	}
	if c.show() == "" {
		e.report(name, stWarn, "does not list a uirefs entry after adding it", "register it by hand: "+c.manualAdd(mcpURL))
		return clientResult{Name: c.name, State: clientFailed, Detail: "entry missing after add"}
	}
	state := clientAdded
	if replaced {
		state = clientReplaced
	}
	e.report(name, stChanged, mcpURL, "")
	return clientResult{Name: c.name, State: state}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(l)
}

// installSkills offers the skills of this repository through `npx skills`.
func (e *initEnv) installSkills(clients []clientResult) []string {
	if e.opts.noSkill {
		e.report("skills", stSkipped, "not installed (--no-skills)", "")
		return nil
	}
	if _, err := e.cmd.LookPath("npx"); err != nil {
		e.report("skills", stSkipped, "npx not found; the MCP guide already explains the library", "optional: install Node.js, then uirefs init again")
		return nil
	}
	var agents []string
	for _, n := range mcpClientNames {
		if _, ok := skillsAgent[n]; !ok {
			continue
		}
		if _, err := e.cmd.LookPath(n); err == nil {
			agents = append(agents, skillsAgent[n])
		}
	}
	if len(agents) == 0 || len(e.skills) == 0 {
		e.report("skills", stSkipped, "no supported agent found on PATH", "")
		return nil
	}
	if e.noAnswers() {
		e.report("skills", stSkipped, "not installed: no terminal to ask", "install them with: uirefs init --yes")
		return nil
	}
	if !e.confirm(fmt.Sprintf("Install the %d uirefs skills for %s?", len(e.skills), strings.Join(agents, ", ")), true) {
		e.report("skills", stSkipped, "not installed", "")
		return nil
	}
	args := []string{"-y", "skills", "add", skillsRepo}
	for _, s := range e.skills {
		args = append(args, "--skill", s)
	}
	args = append(args, "-g")
	for _, a := range agents {
		args = append(args, "-a", a)
	}
	args = append(args, "-y")
	if e.opts.dry {
		e.report("skills", stOK, "would run: npx "+strings.Join(args, " "), "")
		return e.skills
	}
	ctx, cancel := context.WithTimeout(context.Background(), skillsTimeout)
	defer cancel()
	if out, err := e.cmd.Run(ctx, "", "npx", args...); err != nil {
		e.report("skills", stWarn, "npx skills failed: "+lastLine(out), "run it by hand: npx "+strings.Join(args, " "))
		return nil
	}
	e.report("skills", stOK, fmt.Sprintf("%d installed for %s", len(e.skills), strings.Join(agents, ", ")), "")
	return e.skills
}

func (e *initEnv) finalScreen(sum initSummary, set settings) {
	var connected []string
	for _, c := range sum.Clients {
		if c.connected() {
			connected = append(connected, c.Name)
		}
	}
	w := e.out
	fmt.Fprintf(w, "\nuirefs is ready.\n\n")
	fmt.Fprintf(w, "  Web UI   %s\n", sum.WebURL)
	fmt.Fprintf(w, "  MCP      %s\n", sum.MCPURL)
	if len(connected) > 0 {
		fmt.Fprintf(w, "  Agents   connected: %s\n", strings.Join(connected, ", "))
	} else {
		fmt.Fprintf(w, "  Agents   none connected yet. Add the MCP URL to your agent as a streamable HTTP server, no auth:\n")
		fmt.Fprintf(w, "           {\"mcpServers\": {\"uirefs\": {\"type\": \"http\", \"url\": \"%s\"}}}\n", sum.MCPURL)
	}
	fmt.Fprintf(w, "  Data     %s\n", e.tilde(set.Data))
	fmt.Fprintf(w, "\nCapture from your phone and browser:\n  %s\n", sum.SetupURL)
	if set.PublicURL == "" {
		fmt.Fprintf(w, "  (a phone cannot reach 127.0.0.1: for that, run uirefs init --public-url <your private URL>)\n")
	}
	fmt.Fprintf(w, "\nTry it with your agent:\n  Save https://… to uirefs\n  Process my uirefs inbox\n")
	fmt.Fprintf(w, "\nNo login: keep uirefs on localhost or a private network.\n")
}
