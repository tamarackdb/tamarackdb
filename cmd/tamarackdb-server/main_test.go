package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/tamarackdb/tamarackdb/internal/config"
)

func TestRemoveStaleSocketRemovesSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()

	if err := removeStaleSocket(path); err != nil {
		t.Fatalf("removeStaleSocket() error = %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("socket still exists after removeStaleSocket(), Lstat error = %v", err)
	}
}

func TestRemoveStaleSocketMissingPath(t *testing.T) {
	if err := removeStaleSocket(filepath.Join(t.TempDir(), "missing.sock")); err != nil {
		t.Errorf("removeStaleSocket() error = %v, want nil for a missing path", err)
	}
}

func TestRemoveStaleSocketRefusesNonSocket(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, file} {
		if err := removeStaleSocket(path); err == nil {
			t.Errorf("removeStaleSocket(%s) error = nil, want refusal", path)
		}
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s was removed: %v", path, err)
		}
	}
}

func TestListenUnixAppliesMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o660} {
		path := filepath.Join(t.TempDir(), "s.sock")
		l, err := listenUnix(path, mode)
		if err != nil {
			t.Fatalf("listenUnix() error = %v", err)
		}
		info, err := os.Stat(path)
		l.Close()
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != mode {
			t.Errorf("socket mode = %o, want %o", perm, mode)
		}
	}
}

func TestListenUnixRestoresUmask(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	l, err := listenUnix(filepath.Join(t.TempDir(), "s.sock"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if got := syscall.Umask(0o022); got != 0o022 {
		t.Errorf("umask after listenUnix = %o, want 022", got)
	}
}

func TestListenUnixNamesAMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	_, err := listenUnix(filepath.Join(dir, "s.sock"), 0o600)
	if err == nil || !strings.Contains(err.Error(), "socket directory "+dir+" does not exist") {
		t.Fatalf("listenUnix() error = %v, want it to name the missing directory", err)
	}
}

func TestRequireDatabaseRefusesAMissingFile(t *testing.T) {
	dir := t.TempDir()
	err := requireDatabase(config.Config{DataDir: filepath.Join(dir, "missing")})
	if err == nil || !strings.Contains(err.Error(), "tamarackdb-init --data-dir") {
		t.Fatalf("requireDatabase() = %v, want an error pointing to tamarackdb-init", err)
	}
}

func TestRequireDatabaseAcceptsAnExistingFile(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := os.WriteFile(cfg.DatabasePath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireDatabase(cfg); err != nil {
		t.Fatalf("requireDatabase() = %v, want nil", err)
	}
}

// writeConfig writes body to a config.toml in a new temporary directory
// and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckConfigFilePrintsOKThenTheResolvedConfig(t *testing.T) {
	path := writeConfig(t, "[server]\nport = 9000\n")
	var out strings.Builder
	if err := checkConfigFile(&out, path); err != nil {
		t.Fatalf("checkConfigFile() error = %v", err)
	}
	got := out.String()
	if !strings.HasPrefix(got, "config OK\n\nsocketPath: ") {
		t.Errorf("output = %q, want it to start with \"config OK\", a blank line, then socketPath", got)
	}
	for _, line := range []string{"port: 9000\n", "dataDir: " + config.DefaultDataDir + "\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("output = %q, want it to contain %q", got, line)
		}
	}
}

func TestCheckConfigFileRefusesAnUnknownKey(t *testing.T) {
	path := writeConfig(t, "[server]\nprot = 9000\n")
	var out strings.Builder
	err := checkConfigFile(&out, path)
	if err == nil || !strings.Contains(err.Error(), "server.prot") {
		t.Fatalf("checkConfigFile() error = %v, want an error naming server.prot", err)
	}
	if out.Len() != 0 {
		t.Errorf("output = %q, want nothing on an invalid config", out.String())
	}
}

// The check runs next to a server already serving: it looks at neither
// the database nor the socket.
func TestCheckConfigFileIgnoresTheDatabaseAndTheSocket(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	path := writeConfig(t, "[server]\n"+
		"socketPath = \""+filepath.Join(missing, "s.sock")+"\"\n"+
		"dataDir = \""+missing+"\"\n")
	var out strings.Builder
	if err := checkConfigFile(&out, path); err != nil {
		t.Fatalf("checkConfigFile() error = %v, want nil with a missing dataDir and socket directory", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("%s exists after checkConfigFile(), Stat error = %v, want it left alone", missing, err)
	}
}
