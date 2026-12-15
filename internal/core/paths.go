package core

import (
	"os"
	"path/filepath"
)

// DefaultDataDir returns the per-user directory that holds instances.json and auth.json.
func DefaultDataDir() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "terminax")
	}
	return "terminax-data"
}
