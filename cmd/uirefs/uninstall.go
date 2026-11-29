package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/uesteibar/uirefs"
)

const uninstallUsage = `usage: uirefs uninstall [options]

Removes the user service, the uirefs MCP entries of the agent CLIs and the
config file. The binary and the data stay unless you ask.

  --binary        also delete the installed binary
  --purge-data    also delete the data directory (permanent)
  --data DIR      data directory (default: from the config)
  --yes, -y       answer yes to every question
  --dry-run       print what would change and change nothing

Environment: UIREFS_UNIT, UIREFS_CONFIG, HERMES_PROFILE.
`

// dataDirMarker is a file every uirefs data directory has; --purge-data
// refuses to delete a directory without it.
const dataDirMarker = "uirefs.db"

type uninstallOpts struct {
	binary, purge bool
}

func uninstallCmd(args []string) (int, error) {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o initOpts
	var u uninstallOpts
	fs.BoolVar(&u.binary, "binary", false, "")
	fs.BoolVar(&u.purge, "purge-data", false, "")
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.yes, "y", false, "")
	fs.BoolVar(&o.dry, "dry-run", false, "")
	fs.String("data", "", "")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Print(uninstallUsage)
			return 0, nil
		}
		return 2, fmt.Errorf("%v (try uirefs uninstall --help)", err)
	}
	if fs.NArg() > 0 {
		return 2, fmt.Errorf("unexpected argument %q (try uirefs uninstall --help)", fs.Arg(0))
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
	return e.uninstall(u), nil
}

func (e *initEnv) uninstall(u uninstallOpts) int {
	fmt.Fprint(e.out, "uirefs uninstall")
	if e.opts.dry {
		fmt.Fprint(e.out, " — dry run, nothing is changed")
	}
	fmt.Fprint(e.out, "\n\n")
	code := 0
	fail := func(name string, err error) {
		e.report(name, stFail, err.Error(), "")
		code = 1
	}

	cfgPath := configPath(e.getenv)
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		e.report("config", stWarn, err.Error(), "")
	}
	set, err := resolveSettings(e.opts.flagValues, e.getenv, cfg, settings{Data: defaultDataDir(e.getenv), Port: defaultPort})
	if err != nil {
		fail("config", err)
		return code
	}
	set.Data = e.expand(set.Data)

	// service
	unit := e.unitName()
	if mgr, err := newServiceManager(e.goos, e.cmd, e.getenv, e.opts.dry); err != nil {
		e.report("service", stSkipped, err.Error(), "")
	} else if removed, err := mgr.Remove(unit); err != nil {
		fail("service", err)
	} else if removed {
		e.report("service", stChanged, unit+" stopped and removed", "")
	} else {
		e.report("service", stUnchanged, unit+" is not installed", "")
	}

	// MCP entries: removing is what was asked, so without a terminal the
	// questions take their default (yes).
	for _, n := range mcpClientNames {
		if _, err := e.cmd.LookPath(n); err != nil {
			continue
		}
		c := mcpClient{name: n, cmd: e.cmd, hermesProfile: e.getenv("HERMES_PROFILE")}
		name := "mcp " + n
		if c.show() == "" {
			e.report(name, stUnchanged, "has no uirefs entry", "")
			continue
		}
		if e.tty && !e.opts.yes && !e.confirm("Remove the uirefs entry from "+n+"?", true) {
			e.report(name, stSkipped, "left as it is", "")
			continue
		}
		if e.opts.dry {
			e.report(name, stOK, "would remove the uirefs entry", "")
		} else if err := c.remove(); err != nil {
			fail(name, err)
		} else {
			e.report(name, stChanged, "uirefs entry removed", "")
		}
	}

	// config
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		e.report("config", stUnchanged, e.tilde(cfgPath)+" does not exist", "")
	} else if e.opts.dry {
		e.report("config", stOK, "would remove "+e.tilde(cfgPath), "")
	} else if err := os.Remove(cfgPath); err != nil {
		fail("config", err)
	} else {
		os.Remove(filepath.Dir(cfgPath)) // only when empty
		e.report("config", stChanged, e.tilde(cfgPath)+" removed", "")
	}

	// binary
	switch {
	case !u.binary:
		e.report("binary", stSkipped, e.tilde(e.exe)+" kept", "delete it too with: uirefs uninstall --binary")
	case e.opts.dry:
		e.report("binary", stOK, "would remove "+e.tilde(e.exe), "")
	default:
		if err := os.Remove(e.exe); err != nil {
			fail("binary", err)
		} else {
			e.report("binary", stChanged, e.tilde(e.exe)+" removed", "")
		}
	}

	// data
	switch {
	case !u.purge:
		e.report("data", stSkipped, e.tilde(set.Data)+" kept", "delete it too with: uirefs uninstall --purge-data")
	default:
		code = max(code, e.purgeData(set.Data))
	}
	if code == 0 {
		fmt.Fprintln(e.out, "\nuirefs is uninstalled.")
	}
	return code
}

func (e *initEnv) purgeData(dir string) int {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		e.report("data", stUnchanged, e.tilde(dir)+" does not exist", "")
		return 0
	}
	home := e.getenv("HOME")
	if dir == "/" || dir == home || filepath.Dir(dir) == dir {
		e.report("data", stFail, "refusing to delete "+dir, "")
		return 1
	}
	if _, err := os.Stat(filepath.Join(dir, dataDirMarker)); err != nil {
		e.report("data", stFail, e.tilde(dir)+" has no "+dataDirMarker+": it does not look like a uirefs data directory, not deleted", "")
		return 1
	}
	if !e.opts.yes {
		if !e.tty {
			e.report("data", stWarn, e.tilde(dir)+" kept: deleting it needs a terminal to confirm or --yes", "")
			return 1
		}
		fmt.Fprintf(e.out, "  %s holds the SQLite file and every asset; deleting it is permanent.\n", e.tilde(dir))
		if !e.confirm("Delete "+e.tilde(dir)+"?", false) {
			e.report("data", stSkipped, e.tilde(dir)+" kept", "")
			return 0
		}
	}
	if e.opts.dry {
		e.report("data", stOK, "would delete "+e.tilde(dir), "")
		return 0
	}
	if err := os.RemoveAll(dir); err != nil {
		e.report("data", stFail, err.Error(), "")
		return 1
	}
	e.report("data", stChanged, e.tilde(dir)+" deleted", "")
	return 0
}

