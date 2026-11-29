package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// commander runs the external programs init talks to (systemctl, launchctl,
// the MCP clients, npx). Tests replace it.
type commander interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, stdin, name string, args ...string) (string, error)
}

type osCommander struct{}

func (osCommander) LookPath(file string) (string, error) { return exec.LookPath(file) }

func (osCommander) Run(ctx context.Context, stdin, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const commandTimeout = 30 * time.Second

// runCmd is a short external command with a time limit.
func runCmd(cmd commander, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	return cmd.Run(ctx, stdin, name, args...)
}

// serviceSpec is everything a unit or a plist needs. The service itself reads
// port and data from the config file; only what the host guard and the
// embeddings need goes in the environment, so a unit does not go stale when
// those change.
type serviceSpec struct {
	Name       string // unit name or launchd label
	Bin        string // installed binary, symlinks resolved
	BuildID    string // version and checksum of the binary: a new binary changes the unit, which restarts the service
	ConfigPath string // set only when it is not the default path
	DataDir    string // plist log location
	PublicURL  string
	EmbedURL   string
	EmbedModel string
}

type envVar struct{ Key, Value string }

func (s serviceSpec) env() ([]envVar, error) {
	var out []envVar
	add := func(k, v string) {
		if v != "" {
			out = append(out, envVar{k, v})
		}
	}
	add(envConfig, s.ConfigPath)
	add(envPublicURL, s.PublicURL)
	add(envEmbedURL, s.EmbedURL)
	add(envEmbedModel, s.EmbedModel)
	for _, v := range append([]string{s.Name, s.Bin, s.DataDir, s.BuildID}, envValues(out)...) {
		if strings.ContainsAny(v, "\r\n\x00") {
			return nil, fmt.Errorf("a service setting has a control character: %q", v)
		}
	}
	return out, nil
}

func envValues(vars []envVar) []string {
	vals := make([]string, len(vars))
	for i, v := range vars {
		vals[i] = v.Value
	}
	return vals
}

var (
	// systemd expands % specifiers everywhere and $ in ExecStart only.
	unitExecEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)
	unitEnvEscaper  = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)
)

func renderUnit(s serviceSpec) (string, error) {
	vars, err := s.env()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Written by `uirefs init` (%s). Run it again to change this file.\n", s.BuildID)
	b.WriteString("[Unit]\nDescription=uirefs, a self-hosted library of UI references\nAfter=network.target\n\n[Service]\n")
	fmt.Fprintf(&b, "ExecStart=\"%s\" serve\n", unitExecEscaper.Replace(s.Bin))
	for _, v := range vars {
		fmt.Fprintf(&b, "Environment=\"%s=%s\"\n", v.Key, unitEnvEscaper.Replace(v.Value))
	}
	b.WriteString("Restart=on-failure\nRestartSec=2\n\n[Install]\nWantedBy=default.target\n")
	return b.String(), nil
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func renderPlist(s serviceSpec) (string, error) {
	vars, err := s.env()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
`)
	fmt.Fprintf(&b, "<!-- Written by `uirefs init` (%s). Run it again to change this file. -->\n", xmlEscape(s.BuildID))
	b.WriteString("<dict>\n")
	fmt.Fprintf(&b, "\t<key>Label</key><string>%s</string>\n", xmlEscape(s.Name))
	fmt.Fprintf(&b, "\t<key>ProgramArguments</key>\n\t<array>\n\t\t<string>%s</string>\n\t\t<string>serve</string>\n\t</array>\n", xmlEscape(s.Bin))
	b.WriteString("\t<key>RunAtLoad</key><true/>\n\t<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>\n")
	log := xmlEscape(filepath.Join(s.DataDir, "uirefs.log"))
	fmt.Fprintf(&b, "\t<key>StandardOutPath</key><string>%s</string>\n\t<key>StandardErrorPath</key><string>%s</string>\n", log, log)
	if len(vars) > 0 {
		b.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
		for _, v := range vars {
			fmt.Fprintf(&b, "\t\t<key>%s</key><string>%s</string>\n", xmlEscape(v.Key), xmlEscape(v.Value))
		}
		b.WriteString("\t</dict>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String(), nil
}

// serviceResult says what installing the service did.
type serviceResult struct {
	Manager   string // "systemd --user" or "launchd"
	Path      string // unit or plist
	Changed   bool   // the unit file was written
	Restarted bool   // the service was (re)started
	Notes     []string
}

var errNoServiceManager = errors.New("no supported service manager")

type serviceManager interface {
	Install(spec serviceSpec) (serviceResult, error)
	// Remove stops and deletes the service; false when there was none.
	Remove(name string) (bool, error)
}

// newServiceManager picks systemd --user on Linux and launchd on macOS.
func newServiceManager(goos string, cmd commander, getenv func(string) string, dry bool) (serviceManager, error) {
	switch goos {
	case "linux":
		if _, err := cmd.LookPath("systemctl"); err != nil {
			return nil, fmt.Errorf("%w: systemctl not found", errNoServiceManager)
		}
		if _, err := runCmd(cmd, "", "systemctl", "--user", "show-environment"); err != nil {
			return nil, fmt.Errorf("%w: systemd --user is not running here", errNoServiceManager)
		}
		return &systemdUser{cmd: cmd, dir: filepath.Join(configHome(getenv), "systemd", "user"), user: getenv("USER"), dry: dry}, nil
	case "darwin":
		return &launchd{cmd: cmd, dir: filepath.Join(getenv("HOME"), "Library", "LaunchAgents"), dry: dry}, nil
	}
	return nil, fmt.Errorf("%w on %s", errNoServiceManager, goos)
}

type systemdUser struct {
	cmd  commander
	dir  string
	user string
	dry  bool
}

func (m *systemdUser) ctl(args ...string) (string, error) {
	return runCmd(m.cmd, "", "systemctl", append([]string{"--user"}, args...)...)
}

func (m *systemdUser) Install(spec serviceSpec) (serviceResult, error) {
	res := serviceResult{Manager: "systemd --user", Path: filepath.Join(m.dir, spec.Name+".service")}
	content, err := renderUnit(spec)
	if err != nil {
		return res, err
	}
	if res.Changed, err = writeIfChanged(res.Path, []byte(content), 0o644, m.dry); err != nil {
		return res, err
	}
	if m.dry {
		res.Restarted = true
		return res, nil
	}
	if res.Changed {
		if out, err := m.ctl("daemon-reload"); err != nil {
			return res, fmt.Errorf("systemctl daemon-reload: %v: %s", err, strings.TrimSpace(out))
		}
	}
	if out, err := m.ctl("enable", spec.Name); err != nil {
		return res, fmt.Errorf("systemctl enable %s: %v: %s", spec.Name, err, strings.TrimSpace(out))
	}
	if _, err := m.ctl("is-active", "--quiet", spec.Name); err != nil || res.Changed {
		if out, err := m.ctl("restart", spec.Name); err != nil {
			return res, fmt.Errorf("systemctl restart %s: %v: %s", spec.Name, err, strings.TrimSpace(out))
		}
		res.Restarted = true
	}
	if note := m.linger(); note != "" {
		res.Notes = append(res.Notes, note)
	}
	return res, nil
}

// linger lets the user service run without a login session. It is a
// per-user setting, so it is only asked for when it is off.
func (m *systemdUser) linger() string {
	if m.user == "" {
		return ""
	}
	if _, err := m.cmd.LookPath("loginctl"); err != nil {
		return ""
	}
	if out, err := runCmd(m.cmd, "", "loginctl", "show-user", m.user, "-p", "Linger"); err == nil && strings.Contains(out, "Linger=yes") {
		return ""
	}
	if _, err := runCmd(m.cmd, "", "loginctl", "enable-linger", m.user); err != nil {
		return "could not enable linger: the service stops when you log out (run: loginctl enable-linger " + m.user + ")"
	}
	return ""
}

func (m *systemdUser) Remove(name string) (bool, error) {
	path := filepath.Join(m.dir, name+".service")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if m.dry {
		return true, nil
	}
	if out, err := m.ctl("disable", "--now", name); err != nil {
		return true, fmt.Errorf("systemctl disable --now %s: %v: %s", name, err, strings.TrimSpace(out))
	}
	if err := os.Remove(path); err != nil {
		return true, err
	}
	m.ctl("daemon-reload")
	return true, nil
}

type launchd struct {
	cmd commander
	dir string
	dry bool
}

func (m *launchd) Install(spec serviceSpec) (serviceResult, error) {
	res := serviceResult{Manager: "launchd", Path: filepath.Join(m.dir, spec.Name+".plist")}
	content, err := renderPlist(spec)
	if err != nil {
		return res, err
	}
	if res.Changed, err = writeIfChanged(res.Path, []byte(content), 0o644, m.dry); err != nil {
		return res, err
	}
	if m.dry {
		res.Restarted = true
		return res, nil
	}
	if err := os.MkdirAll(spec.DataDir, 0o755); err != nil {
		return res, err
	}
	_, listErr := runCmd(m.cmd, "", "launchctl", "list", spec.Name)
	if res.Changed || listErr != nil {
		runCmd(m.cmd, "", "launchctl", "unload", res.Path)
		if out, err := runCmd(m.cmd, "", "launchctl", "load", "-w", res.Path); err != nil {
			return res, fmt.Errorf("launchctl load -w %s: %v: %s", res.Path, err, strings.TrimSpace(out))
		}
		res.Restarted = true
	}
	return res, nil
}

func (m *launchd) Remove(name string) (bool, error) {
	path := filepath.Join(m.dir, name+".plist")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if m.dry {
		return true, nil
	}
	runCmd(m.cmd, "", "launchctl", "unload", path)
	return true, os.Remove(path)
}

// manualCommand is what to run when there is no service manager.
func manualCommand(bin string, s settings) string {
	return fmt.Sprintf("%s serve --port %s --data %s", bin, strconv.Itoa(s.Port), s.Data)
}
