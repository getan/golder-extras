package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An upgraded daemon must be detected by the executable stamp; otherwise up
// keeps talking to old playback code after an install.
func TestDaemonMatchesBuildStamp(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "exe")
	if err := os.WriteFile(exe, []byte("first"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := State{Dir: dir}
	if daemonMatchesBuild(s, exe) {
		t.Fatal("a daemon without a recorded stamp must not match")
	}
	if err := os.WriteFile(filepath.Join(dir, "daemon.build"), []byte(buildStamp(exe)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !daemonMatchesBuild(s, exe) {
		t.Fatal("the recorded stamp must match the same executable")
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(exe, []byte("second-and-longer"), 0o700); err != nil {
		t.Fatal(err)
	}
	if daemonMatchesBuild(s, exe) {
		t.Fatal("a replaced executable must not match the old daemon")
	}
}

func TestReadPIDIgnoresSurroundingWhitespace(t *testing.T) {
	dir := t.TempDir()
	s := State{Dir: dir, PID: filepath.Join(dir, "daemon.pid")}
	if err := os.WriteFile(s.PID, []byte("1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPID(s)
	if err != nil || got != 1234 {
		t.Fatalf("ReadPID = %d, %v; want 1234", got, err)
	}
}
