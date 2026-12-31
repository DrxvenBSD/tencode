package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// settingsDirName is the folder in the user's config folder that holds the
// T-encode settings file, and settingsFileName is the file name inside it.
const (
	settingsDirName  = "tencode"
	settingsFileName = "settings.json"
)

// appSettings holds the choices that survive between runs: the theme name and
// the Icons mode, the last used encoder settings, the named presets and the
// name of the active preset. An empty theme or icon field means "not picked
// yet": T-encode then uses Tokyo Night for the theme and detects the icon mode
// from the installed fonts, as it does on the first run. Encoder is a snapshot
// of the last video defaults used when no preset is active; Preset names the
// active preset, if any.
type appSettings struct {
	Theme   string        `json:"theme,omitempty"`
	Icons   string        `json:"icons,omitempty"`
	Encoder *videoPreset  `json:"encoder,omitempty"`
	Presets []videoPreset `json:"presets,omitempty"`
	Preset  string        `json:"preset,omitempty"`
}

// settingsChange says which part of the settings file a save replaces. The
// other parts already in the file are kept, so a pick on one row never drops
// the saved values of another. Video defaults, the active preset and the
// preset list are always written together, so a saved active preset name is
// always in the saved preset list.
type settingsChange int

const (
	changeTheme settingsChange = iota
	changeIcons
	changeVideoDefaults
)

// Notes shown under the Appearance group when the settings file cannot be
// read or written.
const (
	settingsNoDirNote = "Could not save settings. No user config folder was found."
	settingsReadNote  = "Could not read the settings file. Using the default settings."
	settingsSaveNote  = "Could not save settings. Check that the settings folder is writable."
	settingsFontNote  = "Icon font is not installed."
)

// settingsPath returns the path of the settings file in the user's config
// folder: %APPDATA%\tencode\settings.json on Windows,
// ~/Library/Application Support/tencode/settings.json on macOS, and
// ~/.config/tencode/settings.json on Linux. An empty string means this system
// has no config folder.
func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, settingsDirName, settingsFileName)
}

// readSettings reads the settings file at path. A missing file returns empty
// settings and no error, so a first run keeps the defaults. Other read errors
// and broken JSON return the error, so the Settings page can tell the user.
func readSettings(path string) (appSettings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return appSettings{}, nil
		}
		return appSettings{}, err
	}
	var s appSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return appSettings{}, err
	}
	return s, nil
}

// writeSettings writes the settings file at path and creates its folder when
// needed. It writes a temporary file first and renames it into place, so a
// failed write cannot leave a half-written settings file behind.
func writeSettings(path string, s appSettings) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, settingsFileName+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

// loadSettings applies the saved settings from the settings file at path: the
// theme, the icon mode, the presets, and the video defaults. The last used
// preset wins when it is still in the preset list; otherwise the saved encoder
// settings are used. Missing values, unknown names and values that do not fit
// this FFmpeg build leave the defaults in place, so a first run starts with
// Tokyo Night, the auto-detected icon mode and the built-in video defaults. An
// empty path or an unreadable file sets settingsNote for the Settings page.
func (m *model) loadSettings(path string) {
	m.settingsPath = path
	m.settingsNote = ""
	if path == "" {
		m.settingsNote = settingsNoDirNote
		return
	}
	s, err := readSettings(path)
	if err != nil {
		m.settingsNote = settingsReadNote
		return
	}
	if idx, ok := themeIndex(s.Theme); ok {
		m.setTheme(idx)
	}
	if s.Icons == iconModeFont || s.Icons == iconModePlain {
		m.icons = s.Icons
	}

	// Named presets: skip empty names, duplicates (ignoring case) and the
	// reserved Custom label.
	m.presets = nil
	seen := make(map[string]bool, len(s.Presets))
	for _, p := range s.Presets {
		name := strings.TrimSpace(p.Name)
		key := strings.ToLower(name)
		if name == "" || key == strings.ToLower(presetCustomLabel) || seen[key] {
			continue
		}
		seen[key] = true
		p.Name = name
		m.presets = append(m.presets, p)
	}

	m.activePreset = ""
	if s.Encoder != nil {
		m.setVideoSettings(*s.Encoder)
	}
	if name := strings.TrimSpace(s.Preset); name != "" {
		if i := m.presetIndex(name); i >= 0 {
			m.activePreset = m.presets[i].Name
			m.setVideoSettings(m.presets[i])
		}
	}
}

// saveSettings writes one change to the settings file. It merges with the
// valid values already in the file, so a pick on one row keeps the saved picks
// on the other rows and never stores an auto-detected value as a choice. A
// broken file is replaced by a clean one. On failure settingsNote is set for
// the Settings page.
func (m *model) saveSettings(change settingsChange) {
	if m.settingsPath == "" {
		// loadSettings already set the no-folder note in the real app. A model
		// that never loaded settings (tests) has nothing to save.
		return
	}
	s, err := readSettings(m.settingsPath)
	if err != nil {
		s = appSettings{}
	}
	if _, ok := themeIndex(s.Theme); !ok {
		s.Theme = ""
	}
	if s.Icons != iconModeFont && s.Icons != iconModePlain {
		s.Icons = ""
	}
	switch change {
	case changeTheme:
		s.Theme = themes[m.theme].name
	case changeIcons:
		s.Icons = m.icons
	case changeVideoDefaults:
		vs := m.videoSettings()
		s.Encoder = &vs
		s.Preset = m.activePreset
		s.Presets = append([]videoPreset(nil), m.presets...)
	}
	if err := writeSettings(m.settingsPath, s); err != nil {
		m.settingsNote = settingsSaveNote
		return
	}
	m.settingsNote = ""
}
