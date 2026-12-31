package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Icon font code points from assets/TEncodeIcons.ttf. tools/build_icon_font.py
// builds the font with these code points. T-encode draws them when the Icons
// setting is "Icon font".
//
// The code points are in a Private Use gap that Nerd Fonts leave empty
// (between their weather and Seti icons). A Nerd Font in the terminal covers
// most other Private Use code points with its own glyphs, so it would hide
// the T-encode Icons glyphs if they shared a code point.
const (
	iconFontEncode   = "\ue3e4"
	iconFontCut      = "\ue3e5"
	iconFontSettings = "\ue3e6"
	iconFontHelp     = "\ue3e7"
	iconFontQuit     = "\ue3e8"
)

// Icons setting values on the Settings page.
const (
	iconModeFont  = "font"
	iconModePlain = "plain"
)

// iconFontFile is the file name of the T-encode Icons font.
const iconFontFile = "TEncodeIcons.ttf"

// iconFontAvailable reports whether the icon font is installed. Tests replace
// it so the default Icons setting stays the same on every machine.
var iconFontAvailable = func() bool {
	return iconFontInDirs(iconFontDirs())
}

// iconFontDirs lists the folders where the icon font is usually installed.
func iconFontDirs() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		var dirs []string
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "Microsoft", "Windows", "Fonts"))
		}
		if windir := os.Getenv("WINDIR"); windir != "" {
			dirs = append(dirs, filepath.Join(windir, "Fonts"))
		}
		return dirs
	case "darwin":
		dirs := []string{"/Library/Fonts", "/System/Library/Fonts"}
		if home != "" {
			return append([]string{filepath.Join(home, "Library", "Fonts")}, dirs...)
		}
		return dirs
	default:
		dirs := []string{"/usr/local/share/fonts", "/usr/share/fonts"}
		if home != "" {
			dirs = append([]string{
				filepath.Join(home, ".local", "share", "fonts"),
				filepath.Join(home, ".fonts"),
			}, dirs...)
		}
		return dirs
	}
}

// iconFontInDirs reports whether the icon font file is in one of dirs. It
// checks the folder itself first, then its subfolders: Linux keeps fonts in
// folders such as /usr/share/fonts/truetype.
func iconFontInDirs(dirs []string) bool {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, iconFontFile))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		found := false
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && d.Name() == iconFontFile {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

// defaultIconMode picks the Icons setting for a new session: the icon font
// when it is installed, plain symbols when it is not.
func defaultIconMode() string {
	if iconFontAvailable() {
		return iconModeFont
	}
	return iconModePlain
}
