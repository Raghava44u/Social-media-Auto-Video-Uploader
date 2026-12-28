//go:build !windows

package startup

// SetAutoStart is a no-op on non-Windows platforms.
func SetAutoStart(enabled bool, exePath string) error {
	return nil
}
