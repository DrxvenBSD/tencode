//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

// candidateToolDirs lists the folders to check after PATH. The usual Unix
// install folders are normally on PATH, so only the program folder is added.
func candidateToolDirs() []string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return []string{filepath.Dir(exe)}
}
