//go:build !windows

package credentials

import (
	"os"
	"path/filepath"
)

// SaveSecret provides a local file fallback on non-Windows development machines.
func SaveSecret(appDataDir, name, plaintext string) error {
	if err := os.MkdirAll(appDataDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(appDataDir, name+".cred"), []byte(plaintext), 0600)
}

// LoadSecret reads a stored secret on non-Windows development machines.
func LoadSecret(appDataDir, name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(appDataDir, name+".cred"))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
