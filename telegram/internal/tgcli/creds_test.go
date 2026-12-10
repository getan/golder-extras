package tgcli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The point of this file: `golder-telegram login` must work after ONE prompt,
// with no exported variables, and an explicit environment must still win.

func testState(t *testing.T) State {
	t.Helper()
	s, err := OpenState(t.TempDir())
	if err != nil {
		t.Fatalf("OpenState: %v", err)
	}
	return s
}

func clearEnv(t *testing.T) {
	t.Helper()
	t.Setenv(envAppID, "")
	t.Setenv(envAppHash, "")
	os.Unsetenv(envAppID)
	os.Unsetenv(envAppHash)
}

func TestCredentialsMissingExplainsTheOneCommand(t *testing.T) {
	clearEnv(t)
	s := testState(t)
	_, err := ReadCredentials(s)
	if err == nil {
		t.Fatal("expected an error with no credentials")
	}
	if !strings.Contains(err.Error(), "golder-telegram login") {
		t.Fatalf("the error must name the command that fixes it: %v", err)
	}
}

func TestCredentialsEnvWins(t *testing.T) {
	s := testState(t)
	if err := saveCredentials(s, APICredentials{ID: 111, Hash: strings.Repeat("a", 32)}); err != nil {
		t.Fatalf("save: %v", err)
	}
	t.Setenv(envAppID, "222")
	t.Setenv(envAppHash, strings.Repeat("b", 32))
	got, err := ReadCredentials(s)
	if err != nil {
		t.Fatalf("ReadCredentials: %v", err)
	}
	if got.ID != 222 {
		t.Fatalf("environment must win over the stored pair, got id %d", got.ID)
	}
}

func TestCredentialsFileIsPrivate(t *testing.T) {
	clearEnv(t)
	s := testState(t)
	if err := saveCredentials(s, APICredentials{ID: 7, Hash: strings.Repeat("c", 32)}); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(s.credentialsPath())
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("credentials must be 0600, got %o", perm)
	}
	got, err := ReadCredentials(s)
	if err != nil || got.ID != 7 {
		t.Fatalf("stored pair not read back: %+v %v", got, err)
	}
}

func TestCredentialsRefusesSymlink(t *testing.T) {
	s := testState(t)
	target := filepath.Join(s.Dir, "real.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.credentialsPath()); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := saveCredentials(s, APICredentials{ID: 1, Hash: strings.Repeat("d", 32)}); err == nil {
		t.Fatal("writing through a symlink must be refused")
	}
}

func TestPromptCredentialsReadsOnePair(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader("123456\n" + strings.Repeat("e", 32) + "\n")
	got, err := promptCredentials(in, &out)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if got.ID != 123456 || got.Hash != strings.Repeat("e", 32) {
		t.Fatalf("prompt parsed wrongly: %+v", got)
	}
	if !strings.Contains(out.String(), "my.telegram.org") {
		t.Error("the prompt must say where to get the pair")
	}
}

func TestPromptCredentialsRejectsShortHash(t *testing.T) {
	var out bytes.Buffer
	if _, err := promptCredentials(strings.NewReader("1\nabc\n"), &out); err == nil {
		t.Fatal("a truncated api_hash must be rejected")
	}
}

func TestEnsureCredentialsSavesOnce(t *testing.T) {
	clearEnv(t)
	s := testState(t)
	var out bytes.Buffer
	in := strings.NewReader("42\n" + strings.Repeat("f", 32) + "\n")
	if _, err := ensureCredentials(s, in, &out); err != nil {
		t.Fatalf("first run: %v", err)
	}
	// Second run must not read stdin at all: an empty reader proves it.
	if _, err := ensureCredentials(s, strings.NewReader(""), &out); err != nil {
		t.Fatalf("second run must use the saved pair: %v", err)
	}
}
