package main

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// presetCustomLabel is the Preset row value and the Presets page row that
// stands for the current custom settings.
const presetCustomLabel = "Custom"

// videoPreset is one set of video defaults. A preset with a Name is a named
// preset saved by the user. A videoPreset with an empty Name is a plain
// snapshot, such as the last used encoder settings in the settings file.
type videoPreset struct {
	Name         string `json:"name,omitempty"`
	Format       string `json:"format,omitempty"`
	Encoder      string `json:"encoder,omitempty"`
	Scale        string `json:"scale,omitempty"`
	AudioBitrate string `json:"audioBitrate,omitempty"`
	TwoPass      bool   `json:"twoPass,omitempty"`
}

// videoSettings returns the video defaults as a snapshot.
func (m *model) videoSettings() videoPreset {
	d := m.defaults
	return videoPreset{
		Format:       d.format,
		Encoder:      d.encoder,
		Scale:        d.scale,
		AudioBitrate: d.audioBitrate,
		TwoPass:      d.twoPass,
	}
}

// setVideoSettings copies saved or preset values into the video defaults.
// Values that do not fit this FFmpeg build are skipped: the format, scale and
// audio bitrate must be known options, and the encoder must exist for the
// chosen format, or it falls back to the preferred encoder of that format.
func (m *model) setVideoSettings(v videoPreset) {
	if containsString(formatOptions, v.Format) {
		m.defaults.format = v.Format
	}
	if containsString(scaleOptions, v.Scale) {
		m.defaults.scale = v.Scale
	}
	if containsString(audioBitrateOptions, v.AudioBitrate) {
		m.defaults.audioBitrate = v.AudioBitrate
	}
	m.defaults.twoPass = v.TwoPass
	if m.encoderAvailable(m.defaults.format, v.Encoder) {
		m.defaults.encoder = v.Encoder
	} else {
		m.defaults.encoder = m.preferredEncoder(m.defaults.format)
	}
}

// presetIndex returns the index of the preset with the given name, ignoring
// case, or -1 when no preset has that name.
func (m *model) presetIndex(name string) int {
	for i, p := range m.presets {
		if strings.EqualFold(p.Name, name) {
			return i
		}
	}
	return -1
}

// presetSummary is the one-line description of a set of video defaults.
func presetSummary(v videoPreset) string {
	parts := make([]string, 0, 5)
	for _, part := range []string{v.Format, v.Encoder, v.Scale, v.AudioBitrate} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if v.TwoPass {
		parts = append(parts, "2-Pass")
	}
	return strings.Join(parts, " · ")
}

// presetRowKind tells what a row on the Presets page does.
type presetRowKind int

const (
	presetRowCustom presetRowKind = iota
	presetRowPreset
	presetRowSave
	presetRowDelete
)

// presetRow is one row of the Presets page. index is the preset index for
// presetRowPreset rows.
type presetRow struct {
	kind  presetRowKind
	index int
}

// presetRows lists the Presets page rows: Custom, one row per preset, the
// save action, and the delete action for the active preset.
func (m *model) presetRows() []presetRow {
	rows := make([]presetRow, 0, len(m.presets)+3)
	rows = append(rows, presetRow{kind: presetRowCustom})
	for i := range m.presets {
		rows = append(rows, presetRow{kind: presetRowPreset, index: i})
	}
	rows = append(rows, presetRow{kind: presetRowSave})
	if m.activePreset != "" {
		rows = append(rows, presetRow{kind: presetRowDelete})
	}
	return rows
}

// cyclePreset moves the Preset row between Custom and the saved presets and
// applies the pick to the video defaults. The pick is saved for the next run.
func (m *model) cyclePreset(delta int) {
	names := make([]string, 0, len(m.presets)+1)
	names = append(names, presetCustomLabel)
	for _, p := range m.presets {
		names = append(names, p.Name)
	}
	current := presetCustomLabel
	if m.activePreset != "" {
		current = m.activePreset
	}
	next := m.cycleOption(names, current, delta)
	if next == presetCustomLabel {
		m.activePreset = ""
	} else {
		m.activePreset = next
		if i := m.presetIndex(next); i >= 0 {
			m.setVideoSettings(m.presets[i])
			m.activePreset = m.presets[i].Name
		}
	}
	m.saveSettings(changeVideoDefaults)
}

// openPresets shows the Presets page with the cursor on the active preset,
// or on Custom when the settings are custom.
func (m *model) openPresets() {
	m.state = statePresets
	m.resetPresetPage()
	if m.activePreset != "" {
		if i := m.presetIndex(m.activePreset); i >= 0 {
			m.presetCursor = 1 + i
		}
	}
	if rows := m.presetRows(); m.presetCursor >= len(rows) {
		m.presetCursor = len(rows) - 1
	}
}

// leavePresets returns to the Settings page with the Preset row focused.
func (m *model) leavePresets() {
	m.state = stateDefaults
	m.defaultsFocus = defPreset
	m.resetPresetPage()
}

// resetPresetPage clears the transient Presets page state.
func (m *model) resetPresetPage() {
	m.presetCursor = 0
	m.presetScroll = 0
	m.presetEditing = false
	m.presetInput.Blur()
	m.presetMsg = ""
}

func (m *model) handlePresetsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.presetEditing {
		return m.handlePresetNameKey(msg)
	}
	rows := m.presetRows()
	if m.presetCursor < 0 {
		m.presetCursor = 0
	}
	if m.presetCursor >= len(rows) {
		m.presetCursor = len(rows) - 1
	}
	switch {
	case msg.Code == tea.KeyUp:
		m.presetMsg = ""
		m.presetCursor = (m.presetCursor - 1 + len(rows)) % len(rows)
		m.clampPresetScroll(m.presetVisibleRows(), len(rows))
	case msg.Code == tea.KeyDown:
		m.presetMsg = ""
		m.presetCursor = (m.presetCursor + 1) % len(rows)
		m.clampPresetScroll(m.presetVisibleRows(), len(rows))
	case isEnter(msg):
		return m, m.activatePresetRow(rows[m.presetCursor])
	case msg.Code == tea.KeyEscape:
		m.leavePresets()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

// activatePresetRow runs the action of the focused row on the Presets page.
func (m *model) activatePresetRow(r presetRow) tea.Cmd {
	switch r.kind {
	case presetRowCustom:
		m.activePreset = ""
		m.saveSettings(changeVideoDefaults)
		m.presetMsg = m.presetSaveNote("Custom settings are used and saved for the next start.")
	case presetRowPreset:
		if r.index < 0 || r.index >= len(m.presets) {
			return nil
		}
		p := m.presets[r.index]
		m.activePreset = p.Name
		m.setVideoSettings(p)
		m.saveSettings(changeVideoDefaults)
		m.presetMsg = m.presetSaveNote(fmt.Sprintf("Preset %q is active.", p.Name))
	case presetRowSave:
		return m.startPresetNameEdit()
	case presetRowDelete:
		i := m.presetIndex(m.activePreset)
		if i < 0 {
			return nil
		}
		name := m.presets[i].Name
		m.presets = append(m.presets[:i], m.presets[i+1:]...)
		m.activePreset = ""
		m.presetCursor = 0
		m.presetScroll = 0
		m.saveSettings(changeVideoDefaults)
		m.presetMsg = m.presetSaveNote(fmt.Sprintf("Preset %q deleted. The current settings stay.", name))
	}
	return nil
}

// startPresetNameEdit opens the name field on the save row of the Presets
// page.
func (m *model) startPresetNameEdit() tea.Cmd {
	m.presetEditing = true
	m.presetMsg = ""
	m.presetInput.SetValue("")
	m.configureInput(&m.presetInput)
	m.resizeComponents()
	return m.presetInput.Focus()
}

func (m *model) handlePresetNameKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case isEnter(msg):
		m.commitPresetName()
		return m, nil
	case msg.Code == tea.KeyEscape:
		m.cancelPresetName()
		return m, nil
	}
	if m.presetMsg != "" {
		m.presetMsg = ""
	}
	var cmd tea.Cmd
	m.presetInput, cmd = m.presetInput.Update(msg)
	return m, cmd
}

// commitPresetName saves the current video defaults under the typed name. An
// existing preset with the same name (ignoring case) is overwritten. The
// preset becomes the active preset. An empty or reserved name keeps the name
// field open with a hint.
func (m *model) commitPresetName() {
	name := strings.TrimSpace(m.presetInput.Value())
	if name == "" {
		m.presetMsg = "Enter a preset name, then press Enter."
		return
	}
	if strings.EqualFold(name, presetCustomLabel) {
		m.presetMsg = `"Custom" is reserved for the current settings. Pick another name.`
		return
	}
	m.presetInput.Blur()
	m.presetEditing = false
	m.presetMsg = ""
	i := m.presetIndex(name)
	updated := i >= 0
	vs := m.videoSettings()
	vs.Name = name
	if updated {
		vs.Name = m.presets[i].Name
		m.presets[i] = vs
	} else {
		m.presets = append(m.presets, vs)
		i = len(m.presets) - 1
	}
	name = m.presets[i].Name
	m.activePreset = name
	okMsg := fmt.Sprintf("Preset %q saved and active.", name)
	if updated {
		okMsg = fmt.Sprintf("Preset %q updated and active.", name)
	}
	m.presetCursor = 1 + i
	m.clampPresetScroll(m.presetVisibleRows(), len(m.presetRows()))
	m.saveSettings(changeVideoDefaults)
	m.presetMsg = m.presetSaveNote(okMsg)
}

// presetSaveFailNote is shown when a preset change could not be written. The
// change still applies to this session.
const presetSaveFailNote = "Could not save settings. This change applies until you quit."

// presetSaveNote returns ok when the settings file was written. When the save
// failed, the note says that the change applies only until quitting instead of
// promising it for the next start.
func (m *model) presetSaveNote(ok string) string {
	if m.settingsNote != "" {
		return presetSaveFailNote
	}
	return ok
}

func (m *model) cancelPresetName() {
	m.presetEditing = false
	m.presetInput.SetValue("")
	m.presetInput.Blur()
	m.presetMsg = ""
}

// presetsNoteReserve is the number of rows kept free under the Presets panel
// for the status note, so a note never pushes the panel off a 64x20 screen.
const presetsNoteReserve = 2

// presetVisibleRows is the number of rows the Presets panel shows at once.
func (m *model) presetVisibleRows() int {
	n := m.editorBodyRows() - 3 - 2 - presetsNoteReserve
	if n < 3 {
		n = 3
	}
	return n
}

// clampPresetScroll keeps the cursor inside the visible window of the Presets
// panel.
func (m *model) clampPresetScroll(visible, total int) {
	if visible < 1 {
		visible = 1
	}
	if total == 0 {
		m.presetCursor, m.presetScroll = 0, 0
		return
	}
	if m.presetCursor < 0 {
		m.presetCursor = 0
	}
	if m.presetCursor >= total {
		m.presetCursor = total - 1
	}
	if m.presetCursor < m.presetScroll {
		m.presetScroll = m.presetCursor
	}
	if m.presetCursor >= m.presetScroll+visible {
		m.presetScroll = m.presetCursor - visible + 1
	}
	maxScroll := total - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.presetScroll > maxScroll {
		m.presetScroll = maxScroll
	}
	if m.presetScroll < 0 {
		m.presetScroll = 0
	}
}

func (m *model) presetNoteLines(bw int) []string {
	if m.presetMsg == "" {
		return nil
	}
	if m.settingsNote != "" {
		warn := m.centeredNote("! ", m.pal().yellow, m.presetMsg, m.pal().text, bw)
		return fitNoteGroups(presetsNoteReserve, bw, warn)
	}
	note := m.centeredNote("• ", m.accent(), m.presetMsg, m.pal().muted, bw)
	return fitNoteGroups(presetsNoteReserve, bw, note)
}

// presetRowLine renders one row of the Presets panel. Custom and preset rows
// use the label/value layout of the Settings rows; the save and delete rows
// are action rows.
func (m *model) presetRowLine(r presetRow, focused bool) string {
	bg := color.Color(m.pal().base)
	if focused {
		bg = m.pal().rowBg
	}
	iw := m.innerWidth()
	switch r.kind {
	case presetRowSave:
		if m.presetEditing {
			label := lipgloss.NewStyle().Background(bg).Foreground(m.pal().bright).Bold(true).Render("Name")
			vw := m.valueWidth()
			value := fitANSI(m.presetInput.View(), vw, bg)
			return m.focusPrefix(true, bg) + fitANSI(label, settingLabelWidth, bg) + bgSpaces(1, bg) + value +
				lipgloss.NewStyle().Background(bg).Render(" ")
		}
		line := m.focusPrefix(focused, bg) + st("▸ Save current settings as a preset…", m.accent(), bg, true)
		return fitANSI(line, iw, bg)
	case presetRowDelete:
		line := m.focusPrefix(focused, bg) + st("✕ Delete preset \""+m.activePreset+"\"", m.pal().red, bg, true)
		return fitANSI(line, iw, bg)
	}

	label := presetCustomLabel
	summary := presetSummary(m.videoSettings())
	active := m.activePreset == ""
	if r.kind == presetRowPreset {
		if r.index < 0 || r.index >= len(m.presets) {
			return fitANSI("", iw, bg)
		}
		p := m.presets[r.index]
		label = p.Name
		summary = presetSummary(p)
		active = m.activePreset != "" && strings.EqualFold(p.Name, m.activePreset)
	}
	if active {
		label = "✓ " + label
	}
	labelFg := color.Color(m.pal().text)
	if active {
		labelFg = m.accent()
	}
	if focused {
		labelFg = m.pal().bright
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(labelFg).Bold(focused || active)
	labelText := fitANSI(labelStyle.Render(label), settingLabelWidth, bg) + bgSpaces(1, bg)
	summaryFg := color.Color(m.pal().muted)
	if focused {
		summaryFg = m.pal().bright
	}
	value := fitANSI(st(summary, summaryFg, bg, focused), m.valueWidth(), bg)
	return m.focusPrefix(focused, bg) + labelText + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) renderPresetsView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	rows := m.presetRows()
	vis := m.presetVisibleRows()
	m.clampPresetScroll(vis, len(rows))

	end := m.presetScroll + vis
	if end > len(rows) {
		end = len(rows)
	}
	active := -1
	panelRows := make([]string, 0, end-m.presetScroll)
	for i := m.presetScroll; i < end; i++ {
		focused := i == m.presetCursor
		if focused {
			active = i - m.presetScroll
		}
		panelRows = append(panelRows, m.presetRowLine(rows[i], focused))
	}
	panel := m.renderPanel("Presets", m.accent(), m.pal().border, panelRows, active)

	notes := m.presetNoteLines(bw)
	fixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(fixed+len(notes), bodyRows)
	lines := m.pageHeader(withLogo, "Presets", "save and reuse video defaults")
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	lines = append(lines, notes...)
	return lines
}
