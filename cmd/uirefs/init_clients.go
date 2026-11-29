package main

import (
	"fmt"
	"regexp"
	"strings"
)

const mcpName = "uirefs"

// mcpClientNames are the coding agents whose CLI can register an MCP server.
var mcpClientNames = []string{"claude", "codex", "hermes", "pi"}

// skillsAgent is the name `npx skills` uses for each client that it knows.
var skillsAgent = map[string]string{
	"claude": "claude-code",
	"codex":  "codex",
	"pi":     "pi",
}

// mcpClient drives one agent CLI. hermesProfile only applies to hermes.
type mcpClient struct {
	name          string
	cmd           commander
	hermesProfile string
}

func (c mcpClient) args(rest ...string) (string, []string) {
	if c.name == "hermes" && c.hermesProfile != "" {
		return c.name, append([]string{"-p", c.hermesProfile}, rest...)
	}
	return c.name, rest
}

func (c mcpClient) output(rest ...string) string {
	name, args := c.args(rest...)
	out, err := runCmd(c.cmd, "", name, args...)
	if err != nil {
		return ""
	}
	return out
}

// grepLines keeps the lines that contain word (case-insensitive).
func grepLines(out, word string) string {
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(strings.ToLower(l), word) {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

// show is what the client says about its uirefs entry; empty when none.
func (c mcpClient) show() string {
	switch c.name {
	case "claude", "codex":
		return strings.TrimSpace(c.output("mcp", "get", mcpName))
	case "pi":
		var keep []string
		lines := strings.Split(c.output("mcp", "list"), "\n")
		for i, l := range lines {
			if strings.HasPrefix(strings.ToLower(l), mcpName+":") {
				keep = append(keep, l)
				if i+1 < len(lines) {
					keep = append(keep, lines[i+1])
				}
			}
		}
		return strings.TrimSpace(strings.Join(keep, "\n"))
	default: // hermes
		return grepLines(c.output("mcp", "list"), mcpName)
	}
}

// hasURL reports whether an entry points at exactly this MCP URL.
func hasURL(entry, mcpURL string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(mcpURL) + `(?:$|[\s"',)])`).MatchString(entry)
}

func (c mcpClient) remove() error {
	var rest []string
	switch c.name {
	case "claude":
		rest = []string{"mcp", "remove", "--scope", "user", mcpName}
	default:
		rest = []string{"mcp", "remove", mcpName}
	}
	name, args := c.args(rest...)
	if out, err := runCmd(c.cmd, "", name, args...); err != nil {
		return fmt.Errorf("%s mcp remove: %v: %s", c.name, err, strings.TrimSpace(out))
	}
	return nil
}

func (c mcpClient) add(mcpURL string) error {
	var rest []string
	stdin := ""
	switch c.name {
	case "claude":
		rest = []string{"mcp", "add", "--scope", "user", "--transport", "http", mcpName, mcpURL}
	case "codex", "pi":
		rest = []string{"mcp", "add", mcpName, "--url", mcpURL}
	case "hermes":
		// hermes asks whether the server needs authentication (n), then
		// either "enable all tools?" (Y) or "save anyway?" (Y).
		rest = []string{"mcp", "add", mcpName, "--url", mcpURL}
		stdin = "n\nY\n"
	}
	name, args := c.args(rest...)
	if out, err := runCmd(c.cmd, stdin, name, args...); err != nil {
		return fmt.Errorf("%s mcp add: %v: %s", c.name, err, strings.TrimSpace(out))
	}
	return nil
}

// manualAdd is the command to run by hand when registering failed.
func (c mcpClient) manualAdd(mcpURL string) string {
	switch c.name {
	case "claude":
		return "claude mcp add --scope user --transport http " + mcpName + " " + mcpURL
	case "hermes":
		p := ""
		if c.hermesProfile != "" {
			p = "-p " + c.hermesProfile + " "
		}
		return "hermes " + p + "mcp add " + mcpName + " --url " + mcpURL + "   (authentication: n, enable all tools: Y)"
	}
	return c.name + " mcp add " + mcpName + " --url " + mcpURL
}

// clientState is what init did for one client.
type clientState string

const (
	clientAdded     clientState = "added"
	clientUnchanged clientState = "unchanged"
	clientReplaced  clientState = "replaced"
	clientSkipped   clientState = "skipped"
	clientFailed    clientState = "failed"
)

type clientResult struct {
	Name   string      `json:"name"`
	State  clientState `json:"state"`
	Detail string      `json:"detail,omitempty"`
}

// connected reports whether the client ends up with an entry at the URL.
func (r clientResult) connected() bool {
	return r.State == clientAdded || r.State == clientUnchanged || r.State == clientReplaced
}
