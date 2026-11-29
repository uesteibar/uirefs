package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease writes a release directory like the one scripts/dist.sh makes,
// holding a stand-in binary that records the arguments of `init`.
func fakeRelease(t *testing.T, record string) string {
	t.Helper()
	for _, tool := range []string{"sh", "tar", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	stage, rel := t.TempDir(), t.TempDir()
	script := "#!/bin/sh\necho \"$@\" > '" + record + "'\n"
	if err := os.WriteFile(filepath.Join(stage, "uirefs"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := "uirefs_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	if out, err := exec.Command("tar", "-C", stage, "-czf", filepath.Join(rel, archive), "uirefs").CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	data, _ := os.ReadFile(filepath.Join(rel, archive))
	sum := sha256.Sum256(data)
	line := hex.EncodeToString(sum[:]) + "  " + archive + "\n"
	if err := os.WriteFile(filepath.Join(rel, "checksums.txt"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return rel
}

func runInstallScript(t *testing.T, rel, bin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"../../install.sh"}, args...)...)
	cmd.Env = append(os.Environ(), "UIREFS_RELEASE_URL=file://"+rel, "UIREFS_BIN="+bin, "HOME="+t.TempDir())
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScriptInstallsAndHandsOverToInit(t *testing.T) {
	record := filepath.Join(t.TempDir(), "args")
	rel, bin := fakeRelease(t, record), t.TempDir()

	if out, err := runInstallScript(t, rel, bin, "--yes"); err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	got, err := os.ReadFile(record)
	if err != nil || strings.TrimSpace(string(got)) != "init --yes" {
		t.Fatalf("init was not run with the arguments: %q, %v", got, err)
	}
}

func TestInstallScriptRefusesAChecksumMismatch(t *testing.T) {
	record := filepath.Join(t.TempDir(), "args")
	rel, bin := fakeRelease(t, record), t.TempDir()
	archive := "uirefs_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	f, err := os.OpenFile(filepath.Join(rel, archive), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("tampered")
	f.Close()

	out, err := runInstallScript(t, rel, bin, "--yes")
	if err == nil || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("a corrupted archive must fail on the checksum: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(bin, "uirefs")); err == nil {
		t.Fatal("a binary was installed from a corrupted archive")
	}
}
