package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// setUserConfigDir points the user config folder at root and returns the
// settings file path inside it.
func setUserConfigDir(t *testing.T, root string) string {
	t.Helper()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", root)
		return filepath.Join(root, "tencode", "settings.json")
	case "darwin":
		t.Setenv("HOME", root)
		return filepath.Join(root, "Library", "Application Support", "tencode", "settings.json")
	default:
		t.Setenv("XDG_CONFIG_HOME", root)
		return filepath.Join(root, "tencode", "settings.json")
	}
}

// themeIdx returns the index of the named theme.
func themeIdx(t *testing.T, name string) int {
	t.Helper()
	idx, ok := themeIndex(name)
	if !ok {
		t.Fatalf("theme %q not found", name)
	}
	return idx
}

// mustReadSettings reads the settings file and fails the test on error.
func mustReadSettings(t *testing.T, path string) appSettings {
	t.Helper()
	s, err := readSettings(path)
	if err != nil {
		t.Fatalf("readSettings(%q): %v", path, err)
	}
	return s
}

func TestSettingsPath(t *testing.T) {
	want := setUserConfigDir(t, t.TempDir())
	if got := settingsPath(); got != want {
		t.Errorf("settingsPath() = %q, want %q", got, want)
	}
}

func TestSettingsFileReadWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	if got, err := readSettings(path); err != nil || !reflect.DeepEqual(got, appSettings{}) {
		t.Errorf("missing file: readSettings = %+v, %v; want empty and no error", got, err)
	}

	want := appSettings{Theme: "Purple", Icons: iconModePlain}
	if err := writeSettings(path, want); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	if got := mustReadSettings(t, path); !reflect.DeepEqual(got, want) {
		t.Errorf("readSettings = %+v, want %+v", got, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read settings file: %v", err)
	}
	for _, field := range []string{`"theme": "Purple"`, `"icons": "plain"`} {
		if !strings.Contains(string(data), field) {
			t.Errorf("settings file missing %q:\n%s", field, data)
		}
	}
	// Only the settings file is in the folder: no temporary file stays behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("read settings folder: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Errorf("settings folder = %v, want only settings.json", entries)
	}

	// Writing again replaces the file.
	if err := writeSettings(path, appSettings{Theme: "Nord"}); err != nil {
		t.Fatalf("writeSettings replace: %v", err)
	}
	if got := mustReadSettings(t, path); got.Theme != "Nord" || got.Icons != "" {
		t.Errorf("replaced settings = %+v, want Nord and no icon pick", got)
	}
	// Extra fields are ignored, broken JSON is an error for the caller.
	if err := os.WriteFile(path, []byte(`{"theme":"Blue","icons":"font","extra":1}`), 0o644); err != nil {
		t.Fatalf("write settings with extra field: %v", err)
	}
	if got := mustReadSettings(t, path); got.Theme != "Blue" || got.Icons != iconModeFont {
		t.Errorf("settings with extra field = %+v, want Blue and font", got)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("write broken settings: %v", err)
	}
	if _, err := readSettings(path); err == nil {
		t.Error("broken JSON should return an error")
	}
}

func TestThemeAndIconsPersistBetweenRuns(t *testing.T) {
	dir := makePickerTree(t)
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	cat := themeIdx(t, "Catppuccin")
	purple := themeIdx(t, "Purple")

	// First run with no settings file: Tokyo Night and the auto-detected icon
	// mode (plain, because tests treat the font as not installed).
	first := newHomeModel(uiCatalog(), dir)
	first.loadSettings(path)
	if first.theme != defaultTheme || first.icons != iconModePlain {
		t.Fatalf("first run: theme = %d, icons = %q; want %d and %q", first.theme, first.icons, defaultTheme, iconModePlain)
	}
	if first.settingsNote != "" {
		t.Errorf("first run: settingsNote = %q, want empty", first.settingsNote)
	}
	first.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressDown(first)
	pressDown(first)
	pressEnter(first)
	if first.state != stateDefaults {
		t.Fatalf("state = %v, want defaults", first.state)
	}

	// Changing a video default saves it as the custom encoder settings: the
	// file holds an encoder snapshot, no presets and no active preset.
	pressRight(first) // Format: mp4 -> mkv
	savedEncoder := mustReadSettings(t, path)
	if savedEncoder.Encoder == nil || savedEncoder.Encoder.Format != "mkv" ||
		savedEncoder.Preset != "" || len(savedEncoder.Presets) != 0 {
		t.Fatalf("after Format pick: saved = %+v, want encoder format mkv and no presets", savedEncoder)
	}
	if !first.encoderAvailable("mkv", savedEncoder.Encoder.Encoder) ||
		savedEncoder.Encoder.Scale != "original" || savedEncoder.Encoder.AudioBitrate != "128k" || savedEncoder.Encoder.TwoPass {
		t.Errorf("after Format pick: saved encoder snapshot = %+v", savedEncoder.Encoder)
	}

	// Right on Theme saves only the theme: Icons stays auto-detected, so a
	// theme pick does not freeze the icon mode.
	for i := 0; i < defTheme; i++ {
		pressDown(first)
	}
	pressRight(first)
	if first.theme != cat {
		t.Fatalf("after Right on Theme: theme = %d, want %d", first.theme, cat)
	}
	if saved := mustReadSettings(t, path); saved.Theme != "Catppuccin" || saved.Icons != "" ||
		saved.Encoder == nil || saved.Encoder.Format != "mkv" {
		t.Errorf("after theme pick: saved = %+v, want only theme Catppuccin plus the saved encoder settings", saved)
	}

	// A pick on Icons stores both picks.
	pressDown(first)
	if first.defaultsFocus != defIcons {
		t.Fatalf("defaultsFocus = %d, want %d", first.defaultsFocus, defIcons)
	}
	pressRight(first)
	if first.icons != iconModeFont {
		t.Fatalf("after Right on Icons: icons = %q, want font", first.icons)
	}
	if saved := mustReadSettings(t, path); saved.Theme != "Catppuccin" || saved.Icons != iconModeFont {
		t.Errorf("after icons pick: saved = %+v, want Catppuccin and font", saved)
	}

	// Second run, now with the font installed: the saved picks win over the
	// auto-detection and over the default theme.
	savedFont := iconFontAvailable
	defer func() { iconFontAvailable = savedFont }()
	iconFontAvailable = func() bool { return true }
	second := newHomeModel(uiCatalog(), dir)
	second.loadSettings(path)
	if second.theme != cat || second.icons != iconModeFont {
		t.Fatalf("second run: theme = %d, icons = %q; want Catppuccin and font", second.theme, second.icons)
	}
	second.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	second.state = stateDefaults
	second.defaultsFocus = defTheme
	plain := assertScreenShape(t, second, 64, 20)
	for _, want := range []string{"‹ Catppuccin ›", "‹ Icon font ›", " 7/8 "} {
		if !strings.Contains(plain, want) {
			t.Errorf("second run Settings missing %q:\n%s", want, plain)
		}
	}
	if got := second.accent(); !sameColor(got, themes[cat].pal.purple) {
		t.Errorf("second run Settings accent = %v, want Catppuccin purple", got)
	}

	// A saved plain-symbols pick also stays when the font is installed.
	if err := writeSettings(path, appSettings{Theme: "Purple", Icons: iconModePlain}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	third := newHomeModel(uiCatalog(), dir)
	third.loadSettings(path)
	if third.theme != purple || third.icons != iconModePlain {
		t.Errorf("third run: theme = %d, icons = %q; want Purple and plain", third.theme, third.icons)
	}

	// A file with only a theme keeps Icons auto-detected: with the font
	// installed the next run uses the font. Picking Icons then keeps the
	// saved theme.
	if err := writeSettings(path, appSettings{Theme: "Purple"}); err != nil {
		t.Fatalf("writeSettings theme only: %v", err)
	}
	fourth := newHomeModel(uiCatalog(), dir)
	fourth.loadSettings(path)
	if fourth.theme != purple || fourth.icons != iconModeFont {
		t.Fatalf("theme-only file: theme = %d, icons = %q; want Purple and the auto-detected font", fourth.theme, fourth.icons)
	}
	fourth.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	fourth.state = stateDefaults
	fourth.defaultsFocus = defIcons
	pressRight(fourth) // Icon font -> Plain symbols
	if fourth.icons != iconModePlain {
		t.Fatalf("after Right on Icons: icons = %q, want plain", fourth.icons)
	}
	if saved := mustReadSettings(t, path); saved.Theme != "Purple" || saved.Icons != iconModePlain {
		t.Errorf("after icons pick on a theme-only file: saved = %+v, want Purple and plain", saved)
	}
}

func TestLoadSettingsIgnoresUnknownValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tencode", "settings.json")
	if err := writeSettings(path, appSettings{Theme: "No Such Theme", Icons: "neon"}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	if m.theme != defaultTheme {
		t.Errorf("unknown theme name: theme = %d, want default %d", m.theme, defaultTheme)
	}
	if m.icons != defaultIconMode() {
		t.Errorf("unknown icon mode: icons = %q, want auto-detected %q", m.icons, defaultIconMode())
	}
	if m.settingsNote != "" {
		t.Errorf("unknown values should not warn: settingsNote = %q", m.settingsNote)
	}

	// Picking a theme drops an unknown saved theme name but keeps a valid
	// saved icon mode.
	if err := writeSettings(path, appSettings{Theme: "No Such Theme", Icons: iconModeFont}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defTheme
	pressRight(m)
	if m.settingsNote != "" {
		t.Fatalf("save failed: settingsNote = %q", m.settingsNote)
	}
	wantTheme := themes[(defaultTheme+1)%len(themes)].name
	if saved := mustReadSettings(t, path); saved.Theme != wantTheme || saved.Icons != iconModeFont {
		t.Errorf("saved = %+v, want theme %q and the valid saved font mode", saved, wantTheme)
	}
}

func TestBrokenSettingsFileShowsReadNote(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tencode", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	if m.theme != defaultTheme || m.icons != defaultIconMode() {
		t.Errorf("broken settings: theme = %d, icons = %q; want defaults", m.theme, m.icons)
	}
	if m.settingsNote != settingsReadNote {
		t.Fatalf("settingsNote = %q, want %q", m.settingsNote, settingsReadNote)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defTheme
	plain := assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "Could not read the settings file") {
		t.Errorf("64x20 Settings should show the read note:\n%s", plain)
	}

	// The first pick writes a clean file and clears the note.
	pressRight(m)
	if m.settingsNote != "" {
		t.Fatalf("settingsNote after save = %q, want empty", m.settingsNote)
	}
	wantTheme := themes[(defaultTheme+1)%len(themes)].name
	if saved := mustReadSettings(t, path); saved.Theme != wantTheme || saved.Icons != "" {
		t.Errorf("repaired settings = %+v, want theme %q only", saved, wantTheme)
	}
	plain = assertScreenShape(t, m, 64, 20)
	if strings.Contains(plain, "Could not read the settings file") {
		t.Errorf("read note should clear after a good save:\n%s", plain)
	}
}

func TestSettingsNotes(t *testing.T) {
	dir := t.TempDir()
	m := newHomeModel(uiCatalog(), dir)
	// Point the settings path at a folder, so writing the file fails.
	m.settingsPath = t.TempDir()
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defTheme
	pressRight(m)
	if m.settingsNote != settingsSaveNote {
		t.Fatalf("settingsNote = %q, want %q", m.settingsNote, settingsSaveNote)
	}
	// The picked theme still applies for this session and the note fits 64x20,
	// where it takes the note rows and the video-defaults note hides.
	if m.theme != (defaultTheme+1)%len(themes) {
		t.Errorf("theme = %d, want the pick to apply for this session", m.theme)
	}
	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"Could not save settings", "writable."} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 save-failure note missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	plain = assertScreenShape(t, m, 80, 24)
	for _, want := range []string{"Could not save settings", "These video defaults"} {
		if !strings.Contains(plain, want) {
			t.Errorf("80x24 save-failure page missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})

	// A missing icon font and a failed save share one note instead of hiding
	// either problem. The page keeps 64x20 and 64x26; the wordmark fits from
	// 64x27 with both notes still on screen.
	m.icons = iconModeFont
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"Could not save settings", "Icon font is not installed."} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 combined note missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 26})
	plain = assertScreenShape(t, m, 64, 26)
	for _, want := range []string{"Could not save settings", "Icon font is not installed.", "These video defaults"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x26 combined note missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 27})
	plain = assertScreenShape(t, m, 64, 27)
	for _, want := range []string{"██", "Could not save settings", "Icon font is not installed."} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x27 combined note missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.icons = iconModePlain

	// A later save that works clears the note and writes the file.
	m.settingsPath = filepath.Join(t.TempDir(), "tencode", "settings.json")
	pressRight(m)
	if m.settingsNote != "" {
		t.Fatalf("settingsNote after good save = %q, want empty", m.settingsNote)
	}
	plain = assertScreenShape(t, m, 64, 20)
	if strings.Contains(plain, "Could not save settings") || !strings.Contains(plain, "T-encode Icons font") {
		t.Errorf("the note should return to the icon help after a good save:\n%s", plain)
	}
	wantTheme := themes[(defaultTheme+2)%len(themes)].name
	if saved := mustReadSettings(t, m.settingsPath); saved.Theme != wantTheme || saved.Icons != "" {
		t.Errorf("saved = %+v, want theme %q only", saved, wantTheme)
	}

	// Without a user config folder the page says so instead of failing
	// silently, and the pick still applies for this session.
	none := newHomeModel(uiCatalog(), dir)
	none.loadSettings("")
	if none.settingsPath != "" || none.settingsNote != settingsNoDirNote {
		t.Fatalf("loadSettings(\"\"): path = %q, note = %q; want empty path and %q", none.settingsPath, none.settingsNote, settingsNoDirNote)
	}
	none.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	none.state = stateDefaults
	none.defaultsFocus = defIcons
	pressRight(none)
	if none.settingsNote != settingsNoDirNote {
		t.Errorf("save without config folder: note = %q, want %q", none.settingsNote, settingsNoDirNote)
	}
	if none.icons != iconModeFont {
		t.Errorf("icons = %q, want the pick to apply for this session", none.icons)
	}
	plain = assertScreenShape(t, none, 64, 20)
	if !strings.Contains(plain, "No user config folder") {
		t.Errorf("64x20 Settings should show the no-folder note:\n%s", plain)
	}
}

func TestRunProgramLoadsSavedSettings(t *testing.T) {
	root := t.TempDir()
	path := setUserConfigDir(t, root)
	gruv := themeIdx(t, "Gruvbox")
	if err := writeSettings(path, appSettings{Theme: "Gruvbox", Icons: iconModePlain}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	savedRun := teaRun
	defer func() { teaRun = savedRun }()
	started := false
	teaRun = func(m *model) (tea.Model, error) {
		started = true
		return m, nil
	}

	m := newHomeModel(uiCatalog(), root)
	var errBuf strings.Builder
	if code := runProgram(m, &errBuf, false); code != 0 {
		t.Fatalf("runProgram = %d, stderr = %q", code, errBuf.String())
	}
	if !started {
		t.Fatal("runProgram did not start the TUI")
	}
	if m.theme != gruv || m.icons != iconModePlain {
		t.Errorf("runProgram started with theme = %d, icons = %q; want Gruvbox (%d) and plain", m.theme, m.icons, gruv)
	}
	if m.settingsNote != "" {
		t.Errorf("settingsNote = %q, want empty", m.settingsNote)
	}
}
