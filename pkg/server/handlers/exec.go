package handlers

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// execPlaceholderVars maps hook placeholders to the environment variables
// that carry their values. Placeholders are expanded to shell variable
// references rather than to the values themselves, so a peer-controlled
// filename, alias or IP can never inject shell syntax into the command.
// The same values are also exported to the hook's environment.
var execPlaceholderVars = []struct{ placeholder, env string }{
	{"%f", "LOCALGO_FILE"},
	{"%n", "LOCALGO_NAME"},
	{"%s", "LOCALGO_SIZE"},
	{"%a", "LOCALGO_ALIAS"},
	{"%i", "LOCALGO_IP"},
}

// expandExecPlaceholders rewrites %-placeholders into quoted references to
// the LOCALGO_* environment variables. The shell performs the expansion, so
// values are never re-parsed as shell syntax.
func expandExecPlaceholders(hook string) string {
	for _, p := range execPlaceholderVars {
		ref := `"$` + p.env + `"`
		if runtime.GOOS == "windows" {
			ref = `"%` + p.env + `%"`
		}
		hook = strings.ReplaceAll(hook, p.placeholder, ref)
	}
	return hook
}

// buildExecCmd constructs the shell command for a hook. A blank or
// whitespace-only Shell setting falls back to the platform default instead of
// leaving cmd nil (which previously panicked on cmd.Env).
func buildExecCmd(shell, hook string) *exec.Cmd {
	if parts := strings.Fields(shell); len(parts) > 0 {
		return exec.Command(parts[0], append(parts[1:], hook)...)
	}
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/c", hook)
	}
	return exec.Command("sh", "-c", hook)
}

func (h *ReceiveHandler) runExecHook(filePath, fileName, senderAlias, senderIP string, fileSize int64) {
	if h.config.ExecHook == "" {
		return
	}

	hook := expandExecPlaceholders(h.config.ExecHook)

	go func() {
		h.logger.Infof("Running exec hook: %s", hook)
		cmd := buildExecCmd(h.config.Shell, hook)
		cmd.Env = append(os.Environ(),
			"LOCALGO_FILE="+filePath,
			"LOCALGO_NAME="+fileName,
			fmt.Sprintf("LOCALGO_SIZE=%d", fileSize),
			"LOCALGO_ALIAS="+senderAlias,
			"LOCALGO_IP="+senderIP,
		)
		output, err := cmd.CombinedOutput()
		if err != nil {
			h.logger.Errorf("Exec hook failed: %v, output: %s", err, string(output))
		} else {
			h.logger.Debugf("Exec hook completed, output: %s", string(output))
		}
	}()
}
