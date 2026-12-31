package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// toolNames holds the program file names on this system.
type toolNames struct {
	ffmpeg  string
	ffprobe string
}

// toolNamesForOS uses ffmpeg.exe and ffprobe.exe on Windows and the bare
// names elsewhere.
func toolNamesForOS() toolNames {
	if runtime.GOOS == "windows" {
		return toolNames{ffmpeg: "ffmpeg.exe", ffprobe: "ffprobe.exe"}
	}
	return toolNames{ffmpeg: "ffmpeg", ffprobe: "ffprobe"}
}

// toolSet holds the found program paths. An empty field means "not found".
type toolSet struct {
	ffmpeg  string
	ffprobe string
}

var (
	toolsOnce   sync.Once
	toolsResult toolSet
)

// resolveTools finds ffmpeg and ffprobe once per run: first on PATH, then in
// the folders where FFmpeg is commonly installed. Caching the full paths also
// makes every later FFmpeg call work when PATH does not list them.
func resolveTools() toolSet {
	toolsOnce.Do(func() {
		toolsResult = findTools(exec.LookPath, candidateToolDirs(), toolNamesForOS())
	})
	return toolsResult
}

// ffmpegBinary returns the found ffmpeg path, or "ffmpeg" when nothing was
// found so the command fails with the usual PATH error.
func ffmpegBinary() string {
	if p := resolveTools().ffmpeg; p != "" {
		return p
	}
	return "ffmpeg"
}

// ffprobeBinary returns the found ffprobe path, or "ffprobe" when nothing was
// found.
func ffprobeBinary() string {
	if p := resolveTools().ffprobe; p != "" {
		return p
	}
	return "ffprobe"
}

// missing lists the programs that were not found.
func (t toolSet) missing() []string {
	var missing []string
	if t.ffmpeg == "" {
		missing = append(missing, "ffmpeg")
	}
	if t.ffprobe == "" {
		missing = append(missing, "ffprobe")
	}
	return missing
}

func (t toolSet) complete() bool {
	return t.ffmpeg != "" && t.ffprobe != ""
}

// fillFrom copies the programs that t is missing from other.
func (t *toolSet) fillFrom(other toolSet) {
	if t.ffmpeg == "" {
		t.ffmpeg = other.ffmpeg
	}
	if t.ffprobe == "" {
		t.ffprobe = other.ffprobe
	}
}

// findTools looks for ffmpeg and ffprobe: first on PATH through look, then in
// the given folders. A folder that holds both programs wins over single hits,
// so the pair comes from the same FFmpeg build.
func findTools(look func(string) (string, error), dirs []string, names toolNames) toolSet {
	var set toolSet
	if p, err := look("ffmpeg"); err == nil {
		set.ffmpeg = p
	}
	if p, err := look("ffprobe"); err == nil {
		set.ffprobe = p
	}
	if set.complete() {
		return set
	}
	set.fillFrom(findToolsInDirs(dirs, names))
	return set
}

// findToolsInDirs scans dirs in order. The first folder with both programs
// wins. If no folder has both, the first hit for each program is used.
func findToolsInDirs(dirs []string, names toolNames) toolSet {
	var set toolSet
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		hit := toolSet{
			ffmpeg:  firstToolInDir(dir, names.ffmpeg),
			ffprobe: firstToolInDir(dir, names.ffprobe),
		}
		if hit.complete() {
			return hit
		}
		set.fillFrom(hit)
	}
	return set
}

// firstToolInDir returns the path of name inside dir when that file exists.
func firstToolInDir(dir, name string) string {
	path := filepath.Join(dir, name)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return ""
}
