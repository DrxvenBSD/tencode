//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSplitWindowsPathList(t *testing.T) {
	t.Setenv("TENCODE_TEST_DIR", `C:\Tools\ffmpeg\bin`)
	parts := splitWindowsPathList(`%TENCODE_TEST_DIR%;"C:\ffmpeg\bin";;  C:\ProgramData\chocolatey\bin  ;`)
	want := []string{`C:\Tools\ffmpeg\bin`, `C:\ffmpeg\bin`, `C:\ProgramData\chocolatey\bin`}
	if len(parts) != len(want) {
		t.Fatalf("parts = %q, want %q", parts, want)
	}
	for i := range want {
		if parts[i] != want[i] {
			t.Errorf("parts[%d] = %q, want %q", i, parts[i], want[i])
		}
	}
}

func TestFreebuffFFmpegDirs(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "b6.1.1", "win32-x64")
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "launchers"), 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := freebuffFFmpegDirs(root)
	if len(dirs) != 1 || dirs[0] != want {
		t.Fatalf("freebuffFFmpegDirs = %q, want [%q]", dirs, want)
	}
}

func TestWindowsToolDirsFindsFreebuffRuntime(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	profile := filepath.Join(root, "profile")
	ffDir := filepath.Join(profile, ".config", "freebuff-desktop", "runtimes", "ffmpeg", "b6.1.1", "win32-x64")
	touchTool(t, ffDir, names.ffmpeg)
	touchTool(t, ffDir, names.ffprobe)

	dirs := windowsToolDirs("", nil, profile)
	set := findTools(noPath, dirs, names)
	if set.ffmpeg != filepath.Join(ffDir, names.ffmpeg) || set.ffprobe != filepath.Join(ffDir, names.ffprobe) {
		t.Fatalf("freebuff runtime not found: %+v (dirs %v)", set, dirs)
	}
}

func TestWindowsToolDirsPrefersFolderNextToProgram(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	exeDir := filepath.Join(root, "app")
	registryDir := filepath.Join(root, "registry")
	touchTool(t, exeDir, names.ffmpeg)
	touchTool(t, exeDir, names.ffprobe)
	touchTool(t, registryDir, names.ffmpeg)
	touchTool(t, registryDir, names.ffprobe)

	dirs := windowsToolDirs(exeDir, []string{registryDir}, "")
	set := findTools(noPath, dirs, names)
	if set.ffmpeg != filepath.Join(exeDir, names.ffmpeg) || set.ffprobe != filepath.Join(exeDir, names.ffprobe) {
		t.Fatalf("expected the copy next to the program first, got %+v", set)
	}
}

func TestWindowsToolDirsUsesRegistryDirs(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	registryDir := filepath.Join(root, "registry-ffmpeg")
	touchTool(t, registryDir, names.ffmpeg)
	touchTool(t, registryDir, names.ffprobe)

	dirs := windowsToolDirs("", []string{registryDir}, "")
	set := findTools(noPath, dirs, names)
	if set.ffmpeg != filepath.Join(registryDir, names.ffmpeg) || set.ffprobe != filepath.Join(registryDir, names.ffprobe) {
		t.Fatalf("registry PATH folder not found: %+v (dirs %v)", set, dirs)
	}
}
