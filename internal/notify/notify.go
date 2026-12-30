package notify

import (
	"fmt"
	"os/exec"
	"runtime"
)

// Send posts a native desktop notification when supported by the host OS.
func Send(title, body string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	script := fmt.Sprintf("display notification %q with title %q", body, title)
	return exec.Command("osascript", "-e", script).Run()
}
