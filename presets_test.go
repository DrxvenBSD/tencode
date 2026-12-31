package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// openPresetsPage focuses the Preset row on the Settings page and presses
// Enter to open the Presets page.
func openPresetsPage(t *testing.T, m *model) {
	t.Helper()
	m.state = stateDefaults
	m.defaultsFocus = defPreset
	pressEnter(m)
	if m.state != statePresets {
		t.Fatalf("Enter on Preset row: state = %v, want presets", m.state)
	}
}

// savePresetThroughUI moves the cursor to the save row of the Presets page,
// types name and saves it.
func savePresetThroughUI(t *testing.T, m *model, name string) {
	t.Helper()
	if m.state != statePresets {
		openPresetsPage(t, m)
	}
	saveRow := 1 + len(m.presets)
	for steps := 0; m.presetCursor != saveRow && steps < 100; steps++ {
		pressDown(m)
	}
	if m.presetCursor != saveRow {
		t.Fatalf("could not move the cursor to the save row: cursor = %d, want %d", m.presetCursor, saveRow)
	}
	pressEnter(m)
	if !m.presetEditing {
		t.Fatalf("Enter on the save row did not open the name field (msg %q)", m.presetMsg)
	}
	pressText(m, name)
	pressEnter(m)
	if m.presetEditing {
		t.Fatalf("Enter did not save preset %q (msg %q)", name, m.presetMsg)
	}
}

// addTestPresets appends n simple presets to the model list.
func addTestPresets(m *model, n int) {
	for i := 0; i < n; i++ {
		m.presets = append(m.presets, videoPreset{
			Name:         fmt.Sprintf("Preset %02d", i+1),
			Format:       "mp4",
			Encoder:      m.preferredEncoder("mp4"),
			Scale:        "original",
			AudioBitrate: "128k",
		})
	}
}

func TestPresetsCreateAndApplyAcrossRuns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defFormat

	// Pick custom video defaults: mkv, 1080p, 96k, 2-Pass.
	pressRight(m) // Format: mp4 -> mkv
	pressDown(m)  // Encoder
	pressDown(m)  // Scale
	pressRight(m) // original -> 1080p
	pressDown(m)  // Audio Bitrate
	pressRight(m) // 128k -> 96k
	pressDown(m)  // 2-Pass
	pressRight(m) // off -> on
	pressDown(m)  // Preset
	if m.defaultsFocus != defPreset {
		t.Fatalf("defaultsFocus = %d, want %d", m.defaultsFocus, defPreset)
	}
	want := m.videoSettings()
	if want.Format != "mkv" || want.Scale != "1080p" || want.AudioBitrate != "96k" || !want.TwoPass {
		t.Fatalf("custom defaults = %+v", want)
	}
	if m.activePreset != "" {
		t.Fatalf("activePreset = %q, want empty for custom settings", m.activePreset)
	}

	// The Preset row shows Custom and offers the presets page at 64x20 with
	// all footer hints.
	plain := assertScreenShape(t, m, 64, 20)
	for _, check := range []string{
		"Preset", "‹ Custom ›", " 6/8 ",
		"[↑/↓] move  [←/→] change  [enter] presets  [esc] back  [q] quit",
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 settings Preset row missing %q:\n%s", check, plain)
		}
	}

	// Enter opens the Presets page on the Custom row.
	openPresetsPage(t, m)
	if m.presetCursor != 0 || len(m.presetRows()) != 2 {
		t.Fatalf("fresh Presets page: cursor = %d, rows = %d; want 0 and 2", m.presetCursor, len(m.presetRows()))
	}
	if title := m.View().WindowTitle; title != "T-encode · presets" {
		t.Errorf("presets WindowTitle = %q", title)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{
		"T-encode · ⚙ presets", "save and reuse video defaults", "╭─ Presets ",
		"✓ Custom", presetSummary(want), "▸ Save current settings as a preset…",
		" 1/2 ", "[↑/↓] move  [enter] select  [esc] back  [q] quit",
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page missing %q:\n%s", check, plain)
		}
	}

	// Enter on the save row opens the name field.
	pressDown(m) // Save row
	pressEnter(m)
	if !m.presetEditing || m.state != statePresets {
		t.Fatalf("Enter on save row: editing = %v, state = %v", m.presetEditing, m.state)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{
		"Name", "preset name", " name ● EDITING",
		"[enter] save  [esc] cancel  [←/→] cursor  [ctrl+c] quit",
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 preset name editor missing %q:\n%s", check, plain)
		}
	}

	// "Custom" is reserved and an empty name keeps the field open.
	pressText(m, "custom")
	pressEnter(m)
	if !m.presetEditing || len(m.presets) != 0 || !strings.Contains(m.presetMsg, "reserved") {
		t.Fatalf("reserved name: editing = %v, presets = %d, msg = %q", m.presetEditing, len(m.presets), m.presetMsg)
	}
	if plain = assertScreenShape(t, m, 64, 20); !strings.Contains(plain, `"Custom" is reserved`) {
		t.Errorf("64x20 editor should show the reserved-name hint:\n%s", plain)
	}
	pressEscape(m)
	if m.presetEditing || m.presetMsg != "" {
		t.Fatalf("Esc should cancel the name edit: editing = %v, msg = %q", m.presetEditing, m.presetMsg)
	}
	pressEnter(m)
	pressEnter(m)
	if !m.presetEditing || !strings.Contains(m.presetMsg, "Enter a preset name") {
		t.Fatalf("empty name: editing = %v, msg = %q", m.presetEditing, m.presetMsg)
	}

	// Type a name and save it.
	pressText(m, "Anime 1080p")
	if m.presetMsg != "" {
		t.Errorf("typing should clear the hint: msg = %q", m.presetMsg)
	}
	pressEnter(m)
	if m.presetEditing {
		t.Fatalf("Enter did not save the preset: msg = %q", m.presetMsg)
	}
	if len(m.presets) != 1 || m.presets[0].Name != "Anime 1080p" || m.presets[0].withoutName() != want {
		t.Fatalf("presets = %+v, want one preset Anime 1080p with %+v", m.presets, want)
	}
	if m.activePreset != "Anime 1080p" || m.presetCursor != 1 {
		t.Fatalf("after save: activePreset = %q, cursor = %d; want Anime 1080p and 1", m.activePreset, m.presetCursor)
	}
	if !strings.Contains(m.presetMsg, "saved and active") {
		t.Errorf("presetMsg = %q, want saved and active", m.presetMsg)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{
		"✓ Anime 1080p", "Anime 1080p", presetSummary(want),
		`▸ Save current settings as a preset…`, `✕ Delete preset "Anime 1080p"`,
		`Preset "Anime 1080p" saved and active.`, " 2/4 ",
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page after save missing %q:\n%s", check, plain)
		}
	}

	// The new preset is on disk as the active preset and as the encoder
	// settings snapshot.
	saved := mustReadSettings(t, path)
	if saved.Preset != "Anime 1080p" || len(saved.Presets) != 1 {
		t.Fatalf("saved = %+v, want active preset Anime 1080p with one preset", saved)
	}
	if saved.Presets[0].Name != "Anime 1080p" || saved.Presets[0].withoutName() != want {
		t.Errorf("saved preset = %+v, want Anime 1080p with %+v", saved.Presets[0], want)
	}
	if saved.Encoder == nil || *saved.Encoder != want {
		t.Errorf("saved encoder snapshot = %+v, want %+v", saved.Encoder, want)
	}

	// Esc goes back to Settings with the Preset row focused. The row and the
	// Encoding note name the active preset.
	pressEscape(m)
	if m.state != stateDefaults || m.defaultsFocus != defPreset {
		t.Fatalf("Esc from presets: state = %v, focus = %d; want settings and defPreset", m.state, m.defaultsFocus)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	plain = assertScreenShape(t, m, 80, 24)
	for _, check := range []string{
		"‹ Anime 1080p ›", " 6/8 ", `Preset "Anime 1080p" is used for the next video you open.`,
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("80x24 settings with active preset missing %q:\n%s", check, plain)
		}
	}
	// At 64x20 the Preset row still shows the name.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	if plain = assertScreenShape(t, m, 64, 20); !strings.Contains(plain, "‹ Anime 1080p ›") {
		t.Errorf("64x20 settings missing the active preset row:\n%s", plain)
	}

	// Next start: the saved active preset is applied.
	second := newHomeModel(uiCatalog(), dir)
	second.loadSettings(path)
	if second.activePreset != "Anime 1080p" || len(second.presets) != 1 {
		t.Fatalf("second run: activePreset = %q, presets = %+v", second.activePreset, second.presets)
	}
	if got := second.videoSettings(); got != want {
		t.Errorf("second run defaults = %+v, want %+v", got, want)
	}
	if second.presets[0].Name != "Anime 1080p" || second.presets[0].withoutName() != want {
		t.Errorf("second run preset = %+v, want Anime 1080p with %+v", second.presets[0], want)
	}
	second.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	second.state = stateDefaults
	second.defaultsFocus = defPreset
	if plain = assertScreenShape(t, second, 64, 20); !strings.Contains(plain, "‹ Anime 1080p ›") {
		t.Errorf("second run Settings missing the active preset row:\n%s", plain)
	}

	// Left/Right on the Preset row cycles between Custom and the presets.
	pressRight(second) // Anime 1080p -> Custom
	if second.activePreset != "" {
		t.Fatalf("Right from the only preset: activePreset = %q, want Custom", second.activePreset)
	}
	if got := second.videoSettings(); got != want {
		t.Errorf("picking Custom should keep the values: %+v, want %+v", got, want)
	}
	if saved := mustReadSettings(t, path); saved.Preset != "" || saved.Encoder == nil || *saved.Encoder != want {
		t.Errorf("after picking Custom: saved = %+v, want no active preset and the saved custom values", saved)
	}
	if plain = assertScreenShape(t, second, 64, 20); !strings.Contains(plain, "‹ Custom ›") {
		t.Errorf("Preset row should show Custom:\n%s", plain)
	}
	pressLeft(second) // Custom -> wraps to the last preset
	if second.activePreset != "Anime 1080p" {
		t.Fatalf("Left from Custom: activePreset = %q, want Anime 1080p", second.activePreset)
	}
	if got := second.videoSettings(); got != want {
		t.Errorf("re-picked preset values = %+v, want %+v", got, want)
	}
	if saved := mustReadSettings(t, path); saved.Preset != "Anime 1080p" {
		t.Errorf("after re-picking the preset: saved.Preset = %q, want Anime 1080p", saved.Preset)
	}
}

// withoutName returns a copy of the preset without its name, for comparisons
// with model snapshots.
func (v videoPreset) withoutName() videoPreset {
	v.Name = ""
	return v
}

func TestCustomEditingClearsPresetAndSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	small := videoPreset{Name: "Small", Format: "mkv", Encoder: "libx264", Scale: "720p", AudioBitrate: "64k", TwoPass: true}
	if err := writeSettings(path, appSettings{Presets: []videoPreset{small}, Preset: "Small"}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	if m.activePreset != "Small" {
		t.Fatalf("activePreset = %q, want Small", m.activePreset)
	}
	if got := m.videoSettings(); got != small.withoutName() {
		t.Fatalf("defaults = %+v, want the preset values %+v", got, small.withoutName())
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.state = stateDefaults
	m.defaultsFocus = defFormat
	plain := assertScreenShape(t, m, 80, 24)
	for _, check := range []string{"‹ Small ›", `Preset "Small" is used for the next video you open.`} {
		if !strings.Contains(plain, check) {
			t.Errorf("settings with the Small preset missing %q:\n%s", check, plain)
		}
	}

	// Editing a video default makes the settings custom and saves them.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressLeft(m) // Format: mkv -> mp4
	if m.activePreset != "" {
		t.Fatalf("editing Format should clear the active preset, got %q", m.activePreset)
	}
	if m.defaults.format != "mp4" || m.defaults.scale != "720p" || m.defaults.audioBitrate != "64k" || !m.defaults.twoPass {
		t.Fatalf("defaults after edit = %+v", m.defaults)
	}
	if !m.encoderAvailable(m.defaults.format, m.defaults.encoder) {
		t.Errorf("encoder %q is not valid for %q", m.defaults.encoder, m.defaults.format)
	}
	saved := mustReadSettings(t, path)
	if saved.Preset != "" || saved.Encoder == nil {
		t.Fatalf("saved = %+v, want custom encoder settings and no active preset", saved)
	}
	if saved.Encoder.Format != "mp4" || saved.Encoder.Scale != "720p" || saved.Encoder.AudioBitrate != "64k" || !saved.Encoder.TwoPass {
		t.Errorf("saved custom settings = %+v, want the edited values", saved.Encoder)
	}
	if len(saved.Presets) != 1 || saved.Presets[0] != small {
		t.Errorf("saved presets = %+v, want the Small preset unchanged", saved.Presets)
	}

	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	plain = assertScreenShape(t, m, 80, 24)
	for _, check := range []string{"‹ Custom ›", "These video defaults are used for the next video you open."} {
		if !strings.Contains(plain, check) {
			t.Errorf("settings with custom defaults missing %q:\n%s", check, plain)
		}
	}
	if strings.Contains(plain, `Preset "Small" is used`) {
		t.Errorf("custom settings should not name a preset in the note:\n%s", plain)
	}

	// Next start without an active preset uses the saved custom settings, not
	// the preset values.
	third := newHomeModel(uiCatalog(), dir)
	third.loadSettings(path)
	if third.activePreset != "" {
		t.Fatalf("third run: activePreset = %q, want empty", third.activePreset)
	}
	if third.defaults.format != "mp4" || third.defaults.scale != "720p" || third.defaults.audioBitrate != "64k" || !third.defaults.twoPass {
		t.Errorf("third run defaults = %+v, want the saved custom values", third.defaults)
	}
	if len(third.presets) != 1 || third.presets[0] != small {
		t.Errorf("third run presets = %+v, want Small", third.presets)
	}

	// Picking the preset applies it again; picking Custom keeps its values.
	third.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	third.state = stateDefaults
	third.defaultsFocus = defPreset
	pressRight(third) // Custom -> Small
	if third.activePreset != "Small" {
		t.Fatalf("Right on Preset row: activePreset = %q, want Small", third.activePreset)
	}
	if got := third.videoSettings(); got != small.withoutName() {
		t.Errorf("applied preset values = %+v, want %+v", got, small.withoutName())
	}
	if saved := mustReadSettings(t, path); saved.Preset != "Small" || saved.Encoder == nil || saved.Encoder.Format != "mkv" {
		t.Errorf("saved = %+v, want active preset Small with mkv encoder settings", saved)
	}
	pressRight(third) // Small -> Custom
	if third.activePreset != "" {
		t.Fatalf("Right from Small: activePreset = %q, want Custom", third.activePreset)
	}
	if got := third.videoSettings(); got != small.withoutName() {
		t.Errorf("values after picking Custom = %+v, want the kept preset values %+v", got, small.withoutName())
	}
	if saved := mustReadSettings(t, path); saved.Preset != "" || saved.Encoder == nil || saved.Encoder.Format != "mkv" {
		t.Errorf("saved = %+v, want no active preset and the kept mkv encoder settings", saved)
	}
}

func TestPresetOverwriteAndDelete(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.state = stateDefaults
	m.defaultsFocus = defFormat
	pressRight(m) // Format: mp4 -> mkv

	// Save the current settings as preset "A".
	openPresetsPage(t, m)
	savePresetThroughUI(t, m, "A")
	if len(m.presets) != 1 || m.presets[0].Name != "A" || m.presets[0].Scale != "original" {
		t.Fatalf("presets after save = %+v", m.presets)
	}
	if m.activePreset != "A" {
		t.Fatalf("activePreset = %q, want A", m.activePreset)
	}

	// Change Scale to 1080p: the settings become custom.
	pressEscape(m)
	if m.state != stateDefaults || m.defaultsFocus != defPreset {
		t.Fatalf("Esc from presets: state = %v, focus = %d", m.state, m.defaultsFocus)
	}
	pressUp(m) // 2-Pass
	pressUp(m) // Audio Bitrate
	pressUp(m) // Scale
	if m.defaultsFocus != defScale {
		t.Fatalf("defaultsFocus = %d, want defScale", m.defaultsFocus)
	}
	pressRight(m) // original -> 1080p
	if m.activePreset != "" || m.defaults.scale != "1080p" {
		t.Fatalf("after Scale change: activePreset = %q, scale = %q", m.activePreset, m.defaults.scale)
	}
	if saved := mustReadSettings(t, path); saved.Preset != "" || len(saved.Presets) != 1 || saved.Presets[0].Scale != "original" {
		t.Errorf("saved after custom edit = %+v, want no active preset and the old preset unchanged", saved)
	}

	// Saving under the same name in another case overwrites the preset.
	openPresetsPage(t, m)
	savePresetThroughUI(t, m, "a")
	if len(m.presets) != 1 || m.presets[0].Name != "A" || m.presets[0].Scale != "1080p" {
		t.Fatalf("presets after overwrite = %+v, want A with scale 1080p", m.presets)
	}
	if m.activePreset != "A" || m.defaults.scale != "1080p" {
		t.Fatalf("after overwrite: activePreset = %q, scale = %q", m.activePreset, m.defaults.scale)
	}
	if !strings.Contains(m.presetMsg, "updated and active") {
		t.Errorf("presetMsg = %q, want updated and active", m.presetMsg)
	}
	saved := mustReadSettings(t, path)
	if saved.Preset != "A" || len(saved.Presets) != 1 || saved.Presets[0].Scale != "1080p" {
		t.Errorf("saved after overwrite = %+v, want active preset A with scale 1080p", saved)
	}
	if saved.Encoder == nil || saved.Encoder.Scale != "1080p" {
		t.Errorf("saved encoder settings = %+v, want scale 1080p", saved.Encoder)
	}

	// The delete row sits below the save row and removes the active preset
	// while the current values stay.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressDown(m) // from preset row A to Save
	pressDown(m) // from Save to Delete
	if m.presetCursor != 3 {
		t.Fatalf("presetCursor = %d, want 3 (delete row)", m.presetCursor)
	}
	plain := assertScreenShape(t, m, 64, 20)
	for _, check := range []string{`✕ Delete preset "A"`, " 4/4 "} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page missing %q:\n%s", check, plain)
		}
	}
	pressEnter(m)
	if len(m.presets) != 0 || m.activePreset != "" {
		t.Fatalf("after delete: presets = %+v, activePreset = %q", m.presets, m.activePreset)
	}
	if m.presetCursor != 0 || !strings.Contains(m.presetMsg, "deleted") {
		t.Errorf("after delete: cursor = %d, msg = %q", m.presetCursor, m.presetMsg)
	}
	if m.defaults.format != "mkv" || m.defaults.scale != "1080p" {
		t.Errorf("delete should keep the current values: %+v", m.defaults)
	}
	saved = mustReadSettings(t, path)
	if saved.Preset != "" || len(saved.Presets) != 0 || saved.Encoder == nil || saved.Encoder.Scale != "1080p" {
		t.Errorf("saved after delete = %+v, want no presets, no active preset and the kept encoder settings", saved)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{
		"✓ Custom", "The current settings stay.", "mkv · libx264 · 1080p · 128k", " 1/2 ",
	} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page after delete missing %q:\n%s", check, plain)
		}
	}
	if strings.Contains(plain, "Delete preset") {
		t.Errorf("delete row should hide without an active preset:\n%s", plain)
	}

	// Next start uses the kept custom settings and has no presets.
	next := newHomeModel(uiCatalog(), dir)
	next.loadSettings(path)
	if next.activePreset != "" || len(next.presets) != 0 {
		t.Errorf("next run: activePreset = %q, presets = %+v", next.activePreset, next.presets)
	}
	if next.defaults.format != "mkv" || next.defaults.scale != "1080p" {
		t.Errorf("next run defaults = %+v, want the kept values", next.defaults)
	}
}

func TestPresetNameValidationAndCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	openPresetsPage(t, m)
	pressDown(m) // Save row
	pressEnter(m)
	if !m.presetEditing {
		t.Fatal("Enter on the save row should open the name field")
	}

	// An empty or blank name keeps the field open.
	pressText(m, "   ")
	pressEnter(m)
	if !m.presetEditing || !strings.Contains(m.presetMsg, "Enter a preset name") {
		t.Fatalf("blank name: editing = %v, msg = %q", m.presetEditing, m.presetMsg)
	}

	// A reserved name keeps the field open with a hint.
	pressEscape(m)
	pressEnter(m)
	pressText(m, " Custom ")
	pressEnter(m)
	if !m.presetEditing || len(m.presets) != 0 || !strings.Contains(m.presetMsg, "reserved") {
		t.Fatalf("reserved name: editing = %v, presets = %d, msg = %q", m.presetEditing, len(m.presets), m.presetMsg)
	}

	// "q" types into the name field instead of quitting, and the name stops
	// at 20 characters. Esc throws the typed name away.
	pressEscape(m)
	pressEnter(m)
	pressRune(m, 'q')
	if m.state != statePresets || m.presetInput.Value() != "q" {
		t.Fatalf("typing q in the name field: state = %v, value = %q", m.state, m.presetInput.Value())
	}
	pressText(m, "wertyuiopasdfghjklzxcvbnm")
	if got := m.presetInput.Value(); got != "qwertyuiopasdfghjklz" {
		t.Errorf("name value = %q, want it limited to 20 characters", got)
	}
	pressEscape(m)
	if m.presetEditing || m.presetMsg != "" || m.presetInput.Value() != "" || len(m.presets) != 0 {
		t.Fatalf("Esc cancel: editing = %v, msg = %q, value = %q, presets = %d",
			m.presetEditing, m.presetMsg, m.presetInput.Value(), len(m.presets))
	}
	if plain := assertScreenShape(t, m, 64, 20); strings.Contains(plain, "EDITING") || strings.Contains(plain, "Name") {
		t.Errorf("64x20 page after cancel should return to the row list:\n%s", plain)
	}

	// Esc on the page returns to Settings with the Preset row focused.
	pressEscape(m)
	if m.state != stateDefaults || m.defaultsFocus != defPreset {
		t.Fatalf("Esc from presets: state = %v, focus = %d", m.state, m.defaultsFocus)
	}
}

func TestPresetLoadValidationAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	if err := writeSettings(path, appSettings{
		Presets: []videoPreset{
			{Name: "  Good  ", Format: "mkv", Encoder: "libx264", Scale: "720p", AudioBitrate: "64k"},
			{Name: "", Format: "mp4", Scale: "480p"},
			{Name: "Custom", Format: "mp4", Scale: "480p"},
			{Name: "custom", Format: "mp4", Scale: "480p"},
			{Name: "good", Format: "mp4", Scale: "480p"},
			{Name: "Bad", Format: "avi", Encoder: "ghost", Scale: "4320p", AudioBitrate: "9999k", TwoPass: true},
		},
		Preset:  "Missing",
		Encoder: &videoPreset{Format: "webm", Encoder: "libvpx-vp9", Scale: "480p", AudioBitrate: "64k"},
	}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)

	// Bad names are skipped: empty, reserved Custom, duplicates ignoring case.
	// A missing active preset falls back to the saved encoder settings.
	if len(m.presets) != 2 || m.presets[0].Name != "Good" || m.presets[1].Name != "Bad" {
		t.Fatalf("loaded presets = %+v, want Good and Bad", m.presets)
	}
	if m.activePreset != "" {
		t.Errorf("activePreset = %q, want empty when the saved preset is missing", m.activePreset)
	}
	if m.defaults.format != "webm" || m.defaults.encoder != "libvpx-vp9" || m.defaults.scale != "480p" ||
		m.defaults.audioBitrate != "64k" || m.defaults.twoPass {
		t.Errorf("defaults = %+v, want the saved encoder settings", m.defaults)
	}

	// Applying the Good preset loads its values.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defPreset
	pressRight(m) // Custom -> Good
	if m.activePreset != "Good" || m.defaults.format != "mkv" || m.defaults.encoder != "libx264" ||
		m.defaults.scale != "720p" || m.defaults.audioBitrate != "64k" || m.defaults.twoPass {
		t.Fatalf("after applying Good: active = %q, defaults = %+v", m.activePreset, m.defaults)
	}

	// Applying the Bad preset skips unknown values: the format, scale, audio
	// bitrate and encoder of the previous settings stay valid, and 2-Pass is
	// applied.
	pressRight(m) // Good -> Bad
	if m.activePreset != "Bad" {
		t.Fatalf("activePreset = %q, want Bad", m.activePreset)
	}
	wantEnc := m.preferredEncoder("mkv")
	if m.defaults.format != "mkv" || m.defaults.scale != "720p" || m.defaults.audioBitrate != "64k" ||
		m.defaults.encoder != wantEnc || !m.defaults.twoPass {
		t.Errorf("after applying Bad (invalid values): defaults = %+v, want mkv, 720p, 64k, %s and 2-Pass", m.defaults, wantEnc)
	}

	// Right wraps to Custom; it clears the active preset but keeps the values.
	pressRight(m) // Bad -> Custom
	if m.activePreset != "" {
		t.Fatalf("Right from Bad: activePreset = %q, want Custom", m.activePreset)
	}
	if saved := mustReadSettings(t, path); saved.Preset != "" || saved.Encoder == nil || !saved.Encoder.TwoPass {
		t.Errorf("saved after picking Custom = %+v, want two-pass custom settings", saved)
	}
	pressLeft(m) // Custom -> wraps to Bad
	if m.activePreset != "Bad" {
		t.Errorf("Left from Custom: activePreset = %q, want Bad", m.activePreset)
	}

	// An active preset name matches without case and gets its stored name.
	if err := writeSettings(path, appSettings{
		Presets: []videoPreset{{Name: "Good", Format: "mkv", Encoder: "libx264", Scale: "720p", AudioBitrate: "64k"}},
		Preset:  "good",
	}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	m2 := newHomeModel(uiCatalog(), dir)
	m2.loadSettings(path)
	if m2.activePreset != "Good" || m2.defaults.format != "mkv" || m2.defaults.scale != "720p" ||
		m2.defaults.encoder != "libx264" || m2.defaults.audioBitrate != "64k" || m2.defaults.twoPass {
		t.Errorf("case-insensitive active preset: active = %q, defaults = %+v", m2.activePreset, m2.defaults)
	}

	// A theme pick keeps the presets and the active preset in the file.
	m2.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m2.state = stateDefaults
	m2.defaultsFocus = defTheme
	pressRight(m2)
	saved := mustReadSettings(t, path)
	if saved.Theme == "" || len(saved.Presets) != 1 || saved.Presets[0].Name != "Good" || saved.Preset != "good" {
		t.Errorf("theme pick changed the preset fields: saved = %+v", saved)
	}

	// A settings file from before presets loads with the built-in video
	// defaults, no presets and no active preset.
	if err := os.WriteFile(path, []byte(`{"theme":"Nord","icons":"plain"}`), 0o644); err != nil {
		t.Fatalf("write old settings: %v", err)
	}
	old := newHomeModel(uiCatalog(), dir)
	old.loadSettings(path)
	if old.theme != themeIdx(t, "Nord") || old.icons != iconModePlain {
		t.Errorf("old file: theme = %d, icons = %q; want Nord and plain", old.theme, old.icons)
	}
	if old.activePreset != "" || len(old.presets) != 0 {
		t.Errorf("old file: activePreset = %q, presets = %+v", old.activePreset, old.presets)
	}
	if old.defaults.format != "mp4" || old.defaults.encoder != old.preferredEncoder("mp4") ||
		old.defaults.scale != "original" || old.defaults.audioBitrate != "128k" || old.defaults.twoPass {
		t.Errorf("old file: defaults = %+v, want the built-in defaults", old.defaults)
	}
}

func TestPresetPageScrollingAt64x20(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	addTestPresets(m, 14)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	openPresetsPage(t, m)

	// 16 rows (Custom, 14 presets, Save) but only 11 fit at 64x20.
	plain := assertScreenShape(t, m, 64, 20)
	for _, check := range []string{"✓ Custom", "Preset 01", "Preset 10", " 1/16 "} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page missing %q:\n%s", check, plain)
		}
	}
	for _, hidden := range []string{"Preset 11", "Preset 14", "Save current settings"} {
		if strings.Contains(plain, hidden) {
			t.Errorf("64x20 presets page should scroll past %q:\n%s", hidden, plain)
		}
	}

	// Up from the first row wraps to the save row at the bottom and scrolls
	// the list so the cursor stays visible.
	pressUp(m)
	if m.presetCursor != 15 {
		t.Fatalf("Up from Custom: cursor = %d, want 15", m.presetCursor)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{"Preset 05", "Preset 14", "▸ Save current settings as a preset…", " 16/16 "} {
		if !strings.Contains(plain, check) {
			t.Errorf("scrolled 64x20 presets page missing %q:\n%s", check, plain)
		}
	}
	for _, hidden := range []string{"Preset 04", "Custom"} {
		if strings.Contains(plain, hidden) {
			t.Errorf("scrolled 64x20 presets page should hide %q:\n%s", hidden, plain)
		}
	}

	// Down wraps back to the top.
	pressDown(m)
	if m.presetCursor != 0 || m.presetScroll != 0 {
		t.Fatalf("Down from the last row: cursor = %d, scroll = %d; want 0 and 0", m.presetCursor, m.presetScroll)
	}

	// With an active preset the delete row sits at the end. Opening the page
	// puts the cursor on the active preset, and the delete row scrolls into
	// view when the cursor reaches it.
	m.activePreset = "Preset 03"
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressEscape(m)
	openPresetsPage(t, m)
	if m.presetCursor != 3 {
		t.Fatalf("cursor on open = %d, want 3 (Preset 03)", m.presetCursor)
	}
	pressRepeat(m, tea.KeyUp, 4) // Preset 03 -> Preset 02 -> Preset 01 -> Custom -> wraps to the delete row
	if m.presetCursor != 16 {
		t.Fatalf("Up from Preset 03 four times: cursor = %d, want 16 (delete row)", m.presetCursor)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, check := range []string{`✕ Delete preset "Preset 03"`, "Preset 14", " 17/17 "} {
		if !strings.Contains(plain, check) {
			t.Errorf("64x20 presets page with delete row missing %q:\n%s", check, plain)
		}
	}

	// A tall, wide screen shows every row at once.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	plain = assertScreenShape(t, m, 100, 32)
	for _, check := range []string{"Custom", "Preset 01", "Preset 14", "Save current settings", `✕ Delete preset "Preset 03"`} {
		if !strings.Contains(plain, check) {
			t.Errorf("100x32 presets page missing %q:\n%s", check, plain)
		}
	}
}

func TestRunProgramLoadsActivePreset(t *testing.T) {
	root := t.TempDir()
	path := setUserConfigDir(t, root)
	night := videoPreset{Name: "Night", Format: "mkv", Encoder: "libx264", Scale: "720p", AudioBitrate: "64k", TwoPass: true}
	if err := writeSettings(path, appSettings{Theme: "Nord", Presets: []videoPreset{night}, Preset: "Night"}); err != nil {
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
	if m.activePreset != "Night" || len(m.presets) != 1 {
		t.Fatalf("runProgram started with activePreset = %q, presets = %+v", m.activePreset, m.presets)
	}
	if got := m.videoSettings(); got != night.withoutName() {
		t.Errorf("runProgram defaults = %+v, want the Night preset values %+v", got, night.withoutName())
	}
	if m.theme != themeIdx(t, "Nord") {
		t.Errorf("runProgram theme = %d, want Nord", m.theme)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.state = stateDefaults
	m.defaultsFocus = defPreset
	if plain := assertScreenShape(t, m, 64, 20); !strings.Contains(plain, "‹ Night ›") {
		t.Errorf("Settings should show the active preset from the last run:\n%s", plain)
	}
}

func TestRunProgramAppliesPresetToCommandLineVideo(t *testing.T) {
	root := t.TempDir()
	path := setUserConfigDir(t, root)
	night := videoPreset{Name: "Night", Format: "mkv", Encoder: "libx264", Scale: "720p", AudioBitrate: "64k", TwoPass: true}
	if err := writeSettings(path, appSettings{Presets: []videoPreset{night}, Preset: "Night"}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	savedRun := teaRun
	defer func() { teaRun = savedRun }()
	teaRun = func(m *model) (tea.Model, error) { return m, nil }

	// T-encode video.mp4 adopts the video before the settings are loaded.
	media := uiMedia(root)
	media.InputPath = filepath.Join(root, "clip.mov")
	m := newModel(media, uiCatalog())
	if code := runProgram(m, &strings.Builder{}, false); code != 0 {
		t.Fatalf("runProgram = %d", code)
	}
	if m.format != "mkv" || m.encoder != "libx264" || m.scale != "720p" || m.audioBitrate != "64k" || !m.twoPass {
		t.Errorf("encode form = %s/%s/%s/%s twoPass=%v, want the Night preset values",
			m.format, m.encoder, m.scale, m.audioBitrate, m.twoPass)
	}
	if got, want := m.outputInput.Value(), autoOutputPath(media.InputPath, "mkv"); got != want {
		t.Errorf("output path = %q, want %q", got, want)
	}
	if m.activePreset != "Night" {
		t.Errorf("activePreset = %q, want Night", m.activePreset)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	if plain := assertScreenShape(t, m, 64, 20); !strings.Contains(plain, "‹ libx264 (CPU · H.264) ›") {
		t.Errorf("64x20 encode screen should show the preset encoder:\n%s", plain)
	}
}

func TestPresetSaveFailureShowsWarningAndRecovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	// Point the settings path at a folder so writing the file fails.
	m.settingsPath = t.TempDir()
	openPresetsPage(t, m)
	savePresetThroughUI(t, m, "Night")
	if len(m.presets) != 1 || m.activePreset != "Night" {
		t.Fatalf("failed save should still apply for this session: presets = %+v, active = %q", m.presets, m.activePreset)
	}
	if m.settingsNote != settingsSaveNote || !strings.Contains(m.presetMsg, "Could not save settings") {
		t.Fatalf("failed save: settingsNote = %q, presetMsg = %q", m.settingsNote, m.presetMsg)
	}
	if strings.Contains(m.presetMsg, "saved and active") {
		t.Errorf("failed save must not promise the preset for the next start: %q", m.presetMsg)
	}
	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"! Could not save settings. This change applies", "quit.", "✓ Night"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 failed save page missing %q:\n%s", want, plain)
		}
	}

	// Once the settings folder works again, the next save writes the whole
	// state: the earlier preset, the new preset, and the active preset.
	m.settingsPath = path
	pressDown(m) // from the preset Night row to Save
	pressEnter(m)
	pressText(m, "Day")
	pressEnter(m)
	if m.settingsNote != "" || m.presetEditing {
		t.Fatalf("recovered save: settingsNote = %q, editing = %v (msg %q)", m.settingsNote, m.presetEditing, m.presetMsg)
	}
	if len(m.presets) != 2 || m.activePreset != "Day" || !strings.Contains(m.presetMsg, "saved and active") {
		t.Fatalf("after recovered save: presets = %+v, active = %q, msg = %q", m.presets, m.activePreset, m.presetMsg)
	}
	saved := mustReadSettings(t, path)
	if saved.Preset != "Day" || len(saved.Presets) != 2 || saved.Presets[0].Name != "Night" || saved.Presets[1].Name != "Day" {
		t.Errorf("saved = %+v, want active preset Day with presets Night and Day", saved)
	}
	if saved.Encoder == nil || saved.Encoder.Format != "mp4" {
		t.Errorf("saved encoder settings = %+v, want the custom defaults", saved.Encoder)
	}
}

func TestPresetPageNotesAndWordmarkLayout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tencode", "settings.json")
	m := newHomeModel(uiCatalog(), dir)
	m.loadSettings(path)
	addTestPresets(m, 4)
	m.activePreset = "Preset 02"
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	openPresetsPage(t, m)
	// A failed save shows a two-line warning under the panel.
	m.presetMsg = presetSaveFailNote
	m.settingsNote = settingsSaveNote
	for _, h := range []int{20, 24, 25} {
		m.Update(tea.WindowSizeMsg{Width: 64, Height: h})
		plain := assertScreenShape(t, m, 64, h)
		for _, want := range []string{
			"╭─ Presets ", "! Could not save settings", "quit.", "✓ Preset 02",
			"Save current settings", `✕ Delete preset "Preset 02"`,
		} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x%d presets page missing %q:\n%s", h, want, plain)
			}
		}
		if strings.Contains(plain, "██") {
			t.Errorf("64x%d presets page should not show the wordmark:\n%s", h, plain)
		}
	}
	// From 64x26 the wordmark fits above the panel and the two-line note.
	for _, h := range []int{26, 27, 30} {
		m.Update(tea.WindowSizeMsg{Width: 64, Height: h})
		plain := assertScreenShape(t, m, 64, h)
		for _, want := range []string{"██", "╭─ Presets ", "! Could not save settings", "quit.", "✓ Preset 02"} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x%d presets page missing %q:\n%s", h, want, plain)
			}
		}
	}
}
