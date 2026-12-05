package handlers

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExpandExecPlaceholders_UsesEnvReferences(t *testing.T) {
	hook := `notify-send "Got: %f from %a" %n %s %i`
	got := expandExecPlaceholders(hook)

	if runtime.GOOS == "windows" {
		for _, ref := range []string{`"%LOCALGO_FILE%"`, `"%LOCALGO_ALIAS%"`, `"%LOCALGO_NAME%"`, `"%LOCALGO_SIZE%"`, `"%LOCALGO_IP%"`} {
			if !strings.Contains(got, ref) {
				t.Errorf("expected %s in %q", ref, got)
			}
		}
		return
	}
	for _, ref := range []string{`"$LOCALGO_FILE"`, `"$LOCALGO_ALIAS"`, `"$LOCALGO_NAME"`, `"$LOCALGO_SIZE"`, `"$LOCALGO_IP"`} {
		if !strings.Contains(got, ref) {
			t.Errorf("expected %s in %q", ref, got)
		}
	}
	if strings.Contains(got, "%f") || strings.Contains(got, "%a") {
		t.Errorf("placeholders were not fully expanded: %q", got)
	}
}

func TestBuildExecCmd_WhitespaceShellFallsBack(t *testing.T) {
	cmd := buildExecCmd("   \t ", "echo hi")
	if cmd == nil {
		t.Fatal("buildExecCmd returned nil for a whitespace-only shell")
	}
	if len(cmd.Args) == 0 {
		t.Fatal("expected a non-empty argv")
	}
}

func TestBuildExecCmd_CustomShellKeepsArgs(t *testing.T) {
	cmd := buildExecCmd("bash -x", "echo hi")
	want := []string{"bash", "-x", "echo hi"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("args = %v, want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("args = %v, want %v", cmd.Args, want)
		}
	}
}

// TestExecHook_MaliciousAliasIsNotExecuted proves that a peer-controlled value
// is passed as data, not re-parsed as shell syntax.
func TestExecHook_MaliciousAliasIsNotExecuted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell injection test")
	}

	marker := filepath.Join(t.TempDir(), "pwned")
	hook := expandExecPlaceholders("echo %a")
	cmd := buildExecCmd("", hook)
	cmd.Env = append(os.Environ(), "LOCALGO_ALIAS=$(touch "+marker+")")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hook failed: %v (%s)", err, out)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("injection executed: marker file was created")
	}
	if !strings.Contains(string(out), "$(touch") {
		t.Errorf("expected the value to be printed literally, got %q", out)
	}
}
