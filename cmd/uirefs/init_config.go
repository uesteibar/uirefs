package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Environment variables that configure the service. A variable wins over the
// config file; a flag wins over both.
const (
	envConfig     = "UIREFS_CONFIG"
	envData       = "UIREFS_DATA"
	envPort       = "UIREFS_PORT"
	envPublicURL  = "UIREFS_PUBLIC_URL"
	envEmbedURL   = "UIREFS_EMBED_URL"
	envEmbedModel = "UIREFS_EMBED_MODEL"
	envUnit       = "UIREFS_UNIT"
)

const (
	defaultPort     = 4880
	defaultUnit     = "uirefs"
	serveDefaultDir = "data" // `serve` without any setting keeps the development default
)

// settings is what `uirefs init` writes and `uirefs serve` reads.
type settings struct {
	Data       string `json:"data"`
	Port       int    `json:"port"`
	PublicURL  string `json:"public_url"`
	EmbedURL   string `json:"embed_url"`
	EmbedModel string `json:"embed_model"`
}

// configHome is the base of the user config: XDG_CONFIG_HOME or ~/.config.
func configHome(getenv func(string) string) string {
	if d := getenv("XDG_CONFIG_HOME"); d != "" {
		return d
	}
	return filepath.Join(getenv("HOME"), ".config")
}

func configPath(getenv func(string) string) string {
	if p := getenv(envConfig); p != "" {
		return p
	}
	return filepath.Join(configHome(getenv), "uirefs", "config.json")
}

func defaultDataDir(getenv func(string) string) string {
	base := getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(getenv("HOME"), ".local", "share")
	}
	return filepath.Join(base, "uirefs")
}

// loadConfig reads the config file; a missing file is an empty config.
func loadConfig(path string) (settings, error) {
	var s settings
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func (s settings) marshal() []byte {
	b, _ := json.MarshalIndent(s, "", "  ")
	return append(b, '\n')
}

// overrides carries the flags that were really given (nil when not given).
type overrides struct {
	Data      *string
	Port      *int
	PublicURL *string
}

// resolveSettings applies the precedence flag > env > config file > default.
func resolveSettings(flags overrides, getenv func(string) string, cfg, defaults settings) (settings, error) {
	out := defaults

	if cfg.Data != "" {
		out.Data = cfg.Data
	}
	if cfg.Port != 0 {
		out.Port = cfg.Port
	}
	out.PublicURL = cfg.PublicURL
	out.EmbedURL = cfg.EmbedURL
	out.EmbedModel = cfg.EmbedModel

	if v := getenv(envData); v != "" {
		out.Data = v
	}
	if v := getenv(envPort); v != "" {
		p, err := parsePort(v)
		if err != nil {
			return out, fmt.Errorf("%s: %w", envPort, err)
		}
		out.Port = p
	}
	if v := getenv(envPublicURL); v != "" {
		out.PublicURL = v
	}
	if v := getenv(envEmbedURL); v != "" {
		out.EmbedURL = v
	}
	if v := getenv(envEmbedModel); v != "" {
		out.EmbedModel = v
	}

	if flags.Data != nil {
		out.Data = *flags.Data
	}
	if flags.Port != nil {
		out.Port = *flags.Port
	}
	if flags.PublicURL != nil {
		out.PublicURL = *flags.PublicURL
	}
	return out, nil
}

func parsePort(v string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("port must be a number between 1 and 65535, got %q", v)
	}
	return p, nil
}

// normalizePublicURL checks and trims the URL agents should use.
func normalizePublicURL(v string) (string, error) {
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if v == "" {
		return "", nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("public URL must look like https://name.example.com, got %q", v)
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return "", errors.New("public URL has control characters")
	}
	return v, nil
}

// flagOverrides reads which of --port, --data (and --public-url when the flag
// set has it) were really given on the command line.
func flagOverrides(fs *flag.FlagSet) overrides {
	var o overrides
	fs.Visit(func(f *flag.Flag) {
		g, ok := f.Value.(flag.Getter)
		if !ok {
			return
		}
		switch f.Name {
		case "data":
			v := g.Get().(string)
			o.Data = &v
		case "port":
			v := g.Get().(int)
			o.Port = &v
		case "public-url":
			v := g.Get().(string)
			o.PublicURL = &v
		}
	})
	return o
}

// loadSettings resolves the settings for a command that has parsed its flags
// and applies the ones the rest of the binary reads from the environment.
func loadSettings(fs *flag.FlagSet, defaults settings) (settings, error) {
	cfg, err := loadConfig(configPath(os.Getenv))
	if err != nil {
		return settings{}, err
	}
	s, err := resolveSettings(flagOverrides(fs), os.Getenv, cfg, defaults)
	if err != nil {
		return s, err
	}
	exportEnv(s)
	return s, nil
}

// exportEnv sets the variables the serve, reindex and doctor code reads
// (public host, embeddings) when the environment did not set them.
func exportEnv(s settings) {
	for key, val := range map[string]string{
		envPublicURL:  s.PublicURL,
		envEmbedURL:   s.EmbedURL,
		envEmbedModel: s.EmbedModel,
	} {
		if val != "" && os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}

// writeIfChanged writes content to path (creating the directory) and reports
// whether the file changed. With dry it only reports.
func writeIfChanged(path string, content []byte, mode os.FileMode, dry bool) (bool, error) {
	old, err := os.ReadFile(path)
	if err == nil && bytes.Equal(old, content) {
		return false, nil
	}
	if dry {
		return true, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, mode); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, path)
}
