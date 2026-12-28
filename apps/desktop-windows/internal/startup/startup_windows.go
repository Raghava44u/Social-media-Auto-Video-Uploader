//go:build windows

package startup

import (
	"os/exec"
	"strings"
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
const valueName = "SocialMediaAutoVideoUploader"

// SetAutoStart enables or disables Windows startup launch via HKCU Run registry key.
func SetAutoStart(enabled bool, exePath string) error {
	if enabled {
		cmd := exec.Command("reg", "add", runKey, "/v", valueName, "/t", "REG_SZ", "/d", `"`+strings.TrimSpace(exePath)+`" --minimized`, "/f")
		return cmd.Run()
	}
	cmd := exec.Command("reg", "delete", runKey, "/v", valueName, "/f")
	return cmd.Run()
}
