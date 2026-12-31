package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func touchTool(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func noPath(string) (string, error) {
	return "", errors.New("not on PATH")
}

func TestFindToolsUsesPathFirst(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	other := filepath.Join(root, "other")
	touchTool(t, other, names.ffmpeg)
	touchTool(t, other, names.ffprobe)

	look := func(name string) (string, error) {
		return filepath.Join(root, "path", name), nil
	}
	set := findTools(look, []string{other}, names)
	if set.ffmpeg != filepath.Join(root, "path", "ffmpeg") || set.ffprobe != filepath.Join(root, "path", "ffprobe") {
		t.Fatalf("expected the PATH pair, got %+v", set)
	}
}

func TestFindToolsFallsBackForTheMissingProgram(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	pathDir := filepath.Join(root, "path")
	other := filepath.Join(root, "other")
	touchTool(t, pathDir, names.ffmpeg)
	touchTool(t, other, names.ffmpeg)
	touchTool(t, other, names.ffprobe)

	look := func(name string) (string, error) {
		if name == "ffmpeg" {
			return filepath.Join(pathDir, names.ffmpeg), nil
		}
		return "", errors.New("not on PATH")
	}
	set := findTools(look, []string{other}, names)
	if set.ffmpeg != filepath.Join(pathDir, names.ffmpeg) {
		t.Errorf("ffmpeg = %q, want the copy from PATH", set.ffmpeg)
	}
	if set.ffprobe != filepath.Join(other, names.ffprobe) {
		t.Errorf("ffprobe = %q, want the copy from the other folder", set.ffprobe)
	}
}

func TestFindToolsPairFromDirs(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	onlyFFmpeg := filepath.Join(root, "only-ffmpeg")
	onlyFFprobe := filepath.Join(root, "only-ffprobe")
	both := filepath.Join(root, "both")
	touchTool(t, onlyFFmpeg, names.ffmpeg)
	touchTool(t, onlyFFprobe, names.ffprobe)
	touchTool(t, both, names.ffmpeg)
	touchTool(t, both, names.ffprobe)

	set := findTools(noPath, []string{onlyFFmpeg, onlyFFprobe, both}, names)
	if set.ffmpeg != filepath.Join(both, names.ffmpeg) || set.ffprobe != filepath.Join(both, names.ffprobe) {
		t.Fatalf("expected the pair from %q, got %+v", both, set)
	}
}

func TestFindToolsSingleHitsWhenNoPair(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	touchTool(t, b, names.ffmpeg)
	touchTool(t, a, names.ffprobe)

	set := findTools(noPath, []string{a, b, "relative/dir"}, names)
	if set.ffmpeg != filepath.Join(b, names.ffmpeg) {
		t.Errorf("ffmpeg = %q, want the copy in b", set.ffmpeg)
	}
	if set.ffprobe != filepath.Join(a, names.ffprobe) {
		t.Errorf("ffprobe = %q, want the copy in a", set.ffprobe)
	}
}

func TestFindToolsMissing(t *testing.T) {
	names := toolNamesForOS()
	set := findTools(noPath, []string{t.TempDir()}, names)
	if set.ffmpeg != "" || set.ffprobe != "" {
		t.Fatalf("expected nothing, got %+v", set)
	}
	set = findTools(noPath, []string{"relative/only"}, names)
	if set.ffmpeg != "" || set.ffprobe != "" {
		t.Fatalf("relative folder must be ignored, got %+v", set)
	}
}

func TestFindToolsIgnoresFoldersNamedLikeTools(t *testing.T) {
	names := toolNamesForOS()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, names.ffmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	set := findTools(noPath, []string{root}, names)
	if set.ffmpeg != "" {
		t.Fatalf("a folder must not count as a program, got %+v", set)
	}
}

func TestToolSetHelpers(t *testing.T) {
	empty := toolSet{}
	if got := empty.missing(); len(got) != 2 || got[0] != "ffmpeg" || got[1] != "ffprobe" {
		t.Errorf("missing = %v, want [ffmpeg ffprobe]", got)
	}
	partial := toolSet{ffmpeg: "/x/ffmpeg"}
	if got := partial.missing(); len(got) != 1 || got[0] != "ffprobe" {
		t.Errorf("partial missing = %v, want [ffprobe]", got)
	}
	partial.fillFrom(toolSet{ffmpeg: "/y/ffmpeg", ffprobe: "/y/ffprobe"})
	if partial.ffmpeg != "/x/ffmpeg" || partial.ffprobe != "/y/ffprobe" {
		t.Errorf("fillFrom = %+v, want ffmpeg kept and ffprobe filled", partial)
	}
}

func TestDependencyErrorNamesMissingTools(t *testing.T) {
	msg := dependencyError([]string{"ffmpeg", "ffprobe"}).Error()
	for _, want := range []string{"ffmpeg and ffprobe", "PATH", "winget", "copy ffmpeg and ffprobe", "ffmpeg.exe and ffprobe.exe"} {
		if !strings.Contains(msg, want) {
			t.Errorf("dependency error missing %q:\n%s", want, msg)
		}
	}
	msg = dependencyError([]string{"ffprobe"}).Error()
	if !strings.Contains(msg, "ffprobe could not be found") {
		t.Errorf("dependency error for ffprobe only:\n%s", msg)
	}
}
