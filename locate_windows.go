//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// candidateToolDirs lists Windows folders where FFmpeg is often installed.
// It is used when the inherited PATH has no FFmpeg. Explorer keeps an old
// copy of PATH until it restarts, so the current registry PATH is read too.
func candidateToolDirs() []string {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	return windowsToolDirs(exeDir, registryPathDirs(), os.Getenv("USERPROFILE"))
}

// windowsToolDirs builds the search list in priority order: next to the
// program, the current PATH, the Freebuff runtime and C:\ffmpeg\bin.
func windowsToolDirs(exeDir string, registryDirs []string, profile string) []string {
	var dirs []string
	if exeDir != "" {
		dirs = append(dirs, exeDir)
	}
	dirs = append(dirs, registryDirs...)
	if profile != "" {
		// Freebuff keeps FFmpeg for its own terminal sessions and puts it
		// only on that session PATH. Use the same copy from other launchers.
		dirs = append(dirs, freebuffFFmpegDirs(filepath.Join(profile, ".config", "freebuff-desktop", "runtimes", "ffmpeg"))...)
	}
	dirs = append(dirs, `C:\ffmpeg\bin`)
	return dirs
}

// registryPathDirs reads the user and machine PATH from the registry, the
// same way a newly opened terminal would see it.
func registryPathDirs() []string {
	var dirs []string
	dirs = append(dirs, readRegistryPath(registry.CURRENT_USER, `Environment`)...)
	dirs = append(dirs, readRegistryPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)...)
	return dirs
}

func readRegistryPath(root registry.Key, keyPath string) []string {
	key, err := registry.OpenKey(root, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	value, _, err := key.GetStringValue("Path")
	if err != nil || value == "" {
		return nil
	}
	return splitWindowsPathList(value)
}

// splitWindowsPathList splits a PATH value into folders, removes quotes and
// expands %VARIABLES% such as %USERPROFILE%.
func splitWindowsPathList(value string) []string {
	var dirs []string
	for _, part := range strings.Split(value, ";") {
		part = strings.Trim(strings.TrimSpace(part), `"`)
		if part == "" {
			continue
		}
		if expanded, err := registry.ExpandString(part); err == nil {
			part = strings.TrimSpace(expanded)
		}
		if part != "" {
			dirs = append(dirs, part)
		}
	}
	return dirs
}

// freebuffFFmpegDirs lists the folders two levels below root, where Freebuff
// stores its FFmpeg copies as runtimes\ffmpeg\<version>\<platform>.
func freebuffFFmpegDirs(root string) []string {
	versions, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, version := range versions {
		platforms, err := os.ReadDir(filepath.Join(root, version.Name()))
		if err != nil {
			continue
		}
		for _, platform := range platforms {
			if platform.IsDir() {
				dirs = append(dirs, filepath.Join(root, version.Name(), platform.Name()))
			}
		}
	}
	return dirs
}
