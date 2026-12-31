package main

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// videoExtensions lists the file types offered in the video picker. FFprobe
// still decides whether a chosen file is a playable video.
var videoExtensions = map[string]bool{
	".mp4": true, ".m4v": true, ".mkv": true, ".webm": true, ".mov": true,
	".avi": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true,
	".mts": true, ".m2ts": true, ".ts": true, ".3gp": true, ".ogv": true,
	".vob": true, ".f4v": true, ".asf": true, ".divx": true,
}

const (
	entryParent = iota
	entryDir
	entryFile
)

const (
	maxPickerEntries = 2000
	pickerSizeWidth  = 10

	// pickerMaxVisible caps the list height so the wordmark, header and float
	// keep the dashboard proportions of the settings screen on tall terminals.
	pickerMaxVisible = 12
)

type pickerEntry struct {
	kind int
	name string
	path string
	size int64
}

type pickerState struct {
	dir       string
	entries   []pickerEntry
	cursor    int
	scroll    int
	pathInput textinput.Model
	editing   bool
	probing   bool
	probePath string
	err       string
}

// probeDoneMsg carries the result of probing the picked video file. path is
// the probed file, so a late result from a canceled or replaced probe can be
// ignored.
type probeDoneMsg struct {
	path  string
	media MediaInfo
	err   error
}

// newPickerModel builds a model that opens directly in the video picker, for
// example when T-encode is started with a folder. Esc returns to the home page.
func newPickerModel(catalog EncoderCatalog, dir string) *model {
	m := newHomeModel(catalog, dir)
	m.picker = m.newPickerState(dir)
	m.resizeComponents()
	return m
}

// pickerInputStyles returns the styles of the path field. The cursor uses the
// accent color of the current picker.
func (m *model) pickerInputStyles(cursor color.Color) textinput.Styles {
	state := m.inputStyleState(m.pal().base, m.pal().bright)
	return textinput.Styles{
		Focused: state,
		Blurred: state,
		Cursor: textinput.CursorStyle{
			Color: cursor,
			Shape: tea.CursorBlock,
			Blink: true,
		},
	}
}

func (m *model) newPickerState(dir string) *pickerState {
	if strings.TrimSpace(dir) == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if dir == "" {
		dir = "."
	}

	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "folder or video path"
	ti.CharLimit = 1024
	ti.ShowSuggestions = false
	ti.SetStyles(m.pickerInputStyles(m.pal().blue))

	ps := &pickerState{dir: filepath.Clean(dir), pathInput: ti}
	ps.load()
	return ps
}

// load reads the current folder into entries: parent first, then folders, then
// video files, each group sorted by name.
func (ps *pickerState) load() {
	ps.err = ""
	ps.entries = ps.entries[:0]
	ps.cursor = 0
	ps.scroll = 0

	clean := filepath.Clean(ps.dir)
	parent := filepath.Dir(clean)
	if parent != clean {
		ps.entries = append(ps.entries, pickerEntry{kind: entryParent, name: "..", path: parent})
	}

	items, err := os.ReadDir(clean)
	if err != nil {
		ps.err = fmt.Sprintf("Cannot open folder: %v", err)
	}
	var dirs, files []pickerEntry
	for _, item := range items {
		name := item.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(clean, name)
		if item.IsDir() {
			dirs = append(dirs, pickerEntry{kind: entryDir, name: name, path: full})
			continue
		}
		if !videoExtensions[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		var size int64
		if info, err := item.Info(); err == nil {
			if info.IsDir() {
				continue
			}
			size = info.Size()
		}
		files = append(files, pickerEntry{kind: entryFile, name: name, path: full, size: size})
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].name) < strings.ToLower(dirs[j].name)
	})
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].name) < strings.ToLower(files[j].name)
	})
	ps.entries = append(ps.entries, dirs...)
	ps.entries = append(ps.entries, files...)
	if len(ps.entries) > maxPickerEntries {
		ps.entries = ps.entries[:maxPickerEntries]
	}
}

func (ps *pickerState) videoCount() int {
	n := 0
	for _, e := range ps.entries {
		if e.kind == entryFile {
			n++
		}
	}
	return n
}

func (ps *pickerState) moveCursor(delta int) {
	if len(ps.entries) == 0 {
		return
	}
	ps.cursor += delta
	if ps.cursor < 0 {
		ps.cursor = 0
	}
	if ps.cursor >= len(ps.entries) {
		ps.cursor = len(ps.entries) - 1
	}
	ps.err = ""
}

// clampScroll keeps the cursor inside the visible window of the list.
func (ps *pickerState) clampScroll(visible int) {
	if visible < 1 {
		visible = 1
	}
	if len(ps.entries) == 0 {
		ps.cursor, ps.scroll = 0, 0
		return
	}
	if ps.cursor < 0 {
		ps.cursor = 0
	}
	if ps.cursor >= len(ps.entries) {
		ps.cursor = len(ps.entries) - 1
	}
	if ps.cursor < ps.scroll {
		ps.scroll = ps.cursor
	}
	if ps.cursor >= ps.scroll+visible {
		ps.scroll = ps.cursor - visible + 1
	}
	maxScroll := len(ps.entries) - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if ps.scroll > maxScroll {
		ps.scroll = maxScroll
	}
	if ps.scroll < 0 {
		ps.scroll = 0
	}
}

// ---------- picker actions ----------

func (m *model) pickerGoParent() {
	ps := m.picker
	parent := filepath.Dir(ps.dir)
	if parent == ps.dir {
		return
	}
	prev := filepath.Base(ps.dir)
	ps.dir = parent
	ps.load()
	for i, e := range ps.entries {
		if e.kind == entryDir && strings.EqualFold(e.name, prev) {
			ps.cursor = i
			break
		}
	}
}

func (m *model) pickerGoHome() {
	ps := m.picker
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		ps.err = "Could not find your home folder. Press / to type a path."
		return
	}
	if abs, err := filepath.Abs(home); err == nil {
		home = abs
	}
	home = filepath.Clean(home)
	if sameFilePath(home, ps.dir) {
		return
	}
	ps.dir = home
	ps.load()
}

func (m *model) pickerActivate() tea.Cmd {
	ps := m.picker
	if len(ps.entries) == 0 {
		return nil
	}
	e := ps.entries[ps.cursor]
	switch e.kind {
	case entryParent:
		m.pickerGoParent()
		return nil
	case entryDir:
		ps.dir = e.path
		ps.load()
		return nil
	default:
		return m.startProbe(e.path)
	}
}

func (m *model) startProbe(path string) tea.Cmd {
	ps := m.picker
	ps.probing = true
	ps.probePath = path
	ps.err = ""
	return func() tea.Msg {
		media, err := probeMedia(path)
		return probeDoneMsg{path: path, media: media, err: err}
	}
}

func (m *model) handleProbeDone(msg probeDoneMsg) (tea.Model, tea.Cmd) {
	ps := m.picker
	if ps == nil || !ps.probing {
		return m, nil
	}
	// Ignore a late result from a probe that was canceled or replaced.
	if msg.path != ps.probePath {
		return m, nil
	}
	ps.probing = false
	ps.probePath = ""
	if msg.err != nil {
		ps.err = msg.err.Error()
		return m, nil
	}
	m.picker = nil
	if m.pickForCut {
		m.adoptCutMedia(msg.media)
		return m, nil
	}
	m.adoptMedia(msg.media)
	return m, nil
}

func (m *model) startPickerPathEdit() tea.Cmd {
	ps := m.picker
	ps.editing = true
	ps.err = ""
	ps.pathInput.SetValue("")
	ps.pathInput.SetStyles(m.pickerInputStyles(m.accent()))
	m.resizeComponents()
	return ps.pathInput.Focus()
}

// expandUserPath replaces a leading "~" with the user's home folder.
func expandUserPath(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}

func trimPathQuotes(p string) string {
	if len(p) >= 2 {
		if (p[0] == '"' && p[len(p)-1] == '"') || (p[0] == '\'' && p[len(p)-1] == '\'') {
			return strings.TrimSpace(p[1 : len(p)-1])
		}
	}
	return p
}

// commitPickerPath opens the folder or video typed into the path field.
func (m *model) commitPickerPath() tea.Cmd {
	ps := m.picker
	raw := strings.TrimSpace(ps.pathInput.Value())
	if raw == "" {
		ps.editing = false
		ps.pathInput.Blur()
		ps.err = ""
		return nil
	}
	raw = expandUserPath(trimPathQuotes(raw))
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(ps.dir, raw)
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		ps.err = fmt.Sprintf("Invalid path: %s", raw)
		return nil
	}
	abs = filepath.Clean(abs)
	fi, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			ps.err = fmt.Sprintf("Path not found: %s", abs)
		} else {
			ps.err = fmt.Sprintf("Cannot open path: %v", err)
		}
		return nil
	}
	ps.editing = false
	ps.pathInput.Blur()
	ps.pathInput.SetValue("")
	if fi.IsDir() {
		ps.dir = abs
		ps.load()
		return nil
	}
	return m.startProbe(abs)
}

func (m *model) handlePickerPathKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ps := m.picker
	switch {
	case isEnter(msg):
		return m, m.commitPickerPath()
	case msg.Code == tea.KeyEscape:
		ps.editing = false
		ps.pathInput.SetValue("")
		ps.pathInput.Blur()
		ps.err = ""
		return m, nil
	}
	if ps.err != "" {
		ps.err = ""
	}
	var cmd tea.Cmd
	ps.pathInput, cmd = ps.pathInput.Update(msg)
	return m, cmd
}

func (m *model) handlePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ps := m.picker
	if isCtrlC(msg) {
		return m, tea.Quit
	}
	if ps.editing {
		return m.handlePickerPathKey(msg)
	}
	if ps.probing {
		switch {
		case isPlainLetter(msg, "q"):
			return m, tea.Quit
		case msg.Code == tea.KeyEscape:
			// Stop waiting for this probe and go back to the list.
			ps.probing = false
			ps.probePath = ""
		}
		return m, nil
	}

	vis := m.pickerVisibleRows()
	switch {
	case msg.Code == tea.KeyUp:
		ps.moveCursor(-1)
	case msg.Code == tea.KeyDown:
		ps.moveCursor(1)
	case msg.Code == tea.KeyPgUp:
		ps.moveCursor(-vis)
	case msg.Code == tea.KeyPgDown:
		ps.moveCursor(vis)
	case msg.Code == tea.KeyHome:
		ps.cursor = 0
		ps.err = ""
	case msg.Code == tea.KeyEnd:
		ps.cursor = len(ps.entries) - 1
		ps.err = ""
	case msg.Code == tea.KeyLeft:
		m.pickerGoParent()
	case msg.Code == tea.KeyRight || isEnter(msg):
		return m, m.pickerActivate()
	case isPlainLetter(msg, "/"):
		return m, m.startPickerPathEdit()
	case isPlainLetter(msg, "~"):
		m.pickerGoHome()
	case msg.Code == tea.KeyEscape:
		m.startDir = ps.dir
		m.goHome()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

// ---------- picker rendering ----------

// pickerNoteBudget is the largest number of note rows the picker layout can
// keep below the float while still showing the header, borders and one entry.
func (m *model) pickerNoteBudget() int {
	n := m.editorBodyRows() - 3 - 2 - 1
	if n < 0 {
		n = 0
	}
	return n
}

func (m *model) pickerNoteGroups(ps *pickerState, bw int) [][]string {
	if ps.editing {
		// The command line is its own group, so fitNoteGroups always keeps it
		// even when a long error message needs the rest of the note budget.
		var errLines []string
		if ps.err != "" {
			errLines = m.centeredNote("! ", m.pal().red, ps.err, m.pal().text, bw)
		}
		cmd := st("/ ", m.accent(), m.pal().base, true) + ps.pathInput.View()
		return [][]string{errLines, {centerANSI(cmd, bw, m.pal().base)}}
	}
	if ps.probing {
		name := filepath.Base(ps.probePath)
		return [][]string{m.centeredNote("• ", m.accent(), "Opening "+name+"…", m.pal().text, bw)}
	}
	var status []string
	if ps.err != "" {
		status = m.centeredNote("! ", m.pal().red, ps.err, m.pal().text, bw)
	} else if ps.videoCount() == 0 {
		status = m.centeredNote("• ", m.accent(), "No video files in this folder. Press ← to go up, / to type a path, or ~ for your home folder.", m.pal().muted, bw)
	}
	return [][]string{status}
}

func (m *model) pickerNoteLines() []string {
	return fitNoteGroups(m.pickerNoteBudget(), m.blockWidth(), m.pickerNoteGroups(m.picker, m.blockWidth())...)
}

func (m *model) pickerVisibleRows() int {
	vis := m.editorBodyRows() - 3 - len(m.pickerNoteLines()) - 2
	if vis > pickerMaxVisible {
		vis = pickerMaxVisible
	}
	if vis < 1 {
		vis = 1
	}
	return vis
}

func (m *model) renderPickerView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	ps := m.picker

	notes := m.pickerNoteLines()
	vis := m.pickerVisibleRows()
	ps.clampScroll(vis)

	active := -1
	if len(ps.entries) > 0 && ps.cursor >= ps.scroll && ps.cursor < ps.scroll+vis {
		active = ps.cursor - ps.scroll
	}
	rows := m.pickerRows(ps, vis)
	panel := m.renderPanel("Open video", m.accent(), m.pal().border, rows, active)

	compactFixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(compactFixed+len(notes), bodyRows)
	lines := m.pickerHeader(withLogo, ps)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	lines = append(lines, notes...)
	return lines
}

func (m *model) pickerHeader(withLogo bool, ps *pickerState) []string {
	bw := m.blockWidth()
	lines := make([]string, 0, logoHeight+2)
	if withLogo {
		lines = append(lines, m.logoLines(bw)...)
		lines = append(lines, fitANSI("", bw, m.pal().base))
	}
	lines = append(lines, centerANSI(st("Open a video", m.pal().bright, m.pal().base, true), bw, m.pal().base))
	dir := ps.dir
	if dir == "" {
		dir = "."
	}
	lines = append(lines, centerANSI(st(ellipsizeMiddle(dir, bw), m.pal().muted, m.pal().base, false), bw, m.pal().base))
	return lines
}

func (m *model) pickerRows(ps *pickerState, vis int) []string {
	iw := m.innerWidth()
	if len(ps.entries) == 0 {
		return []string{fitANSI(st("  (empty folder)", m.pal().muted, m.pal().base, false), iw, m.pal().base)}
	}
	end := ps.scroll + vis
	if end > len(ps.entries) {
		end = len(ps.entries)
	}
	rows := make([]string, 0, end-ps.scroll)
	for i := ps.scroll; i < end; i++ {
		rows = append(rows, m.pickerRow(ps, i))
	}
	return rows
}

func (m *model) pickerRow(ps *pickerState, i int) string {
	iw := m.innerWidth()
	e := ps.entries[i]
	active := i == ps.cursor
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	dimmed := ps.probing

	acc := m.accent()
	icon := "  "
	iconColor := color.Color(m.pal().muted)
	name := e.name
	nameColor := color.Color(m.pal().text)
	switch e.kind {
	case entryParent:
		icon = "↑ "
		name = "../"
		nameColor = m.pal().muted
	case entryDir:
		icon = "▸ "
		iconColor = acc
		name = e.name + string(filepath.Separator)
		nameColor = acc
	}
	if active {
		nameColor = m.pal().bright
		if e.kind == entryDir {
			iconColor = acc
		}
	}
	if dimmed {
		iconColor = m.pal().muted
		nameColor = m.pal().muted
	}

	iconW := 2
	nameW := iw - focusPrefixWidth - iconW - 2 - pickerSizeWidth - 1
	if nameW < 8 {
		nameW = 8
	}
	name = ellipsizeMiddle(name, nameW)
	sizeText := ""
	if e.kind == entryFile {
		sizeText = formatBytes(e.size)
	}
	bold := active && !dimmed
	line := m.focusPrefix(active, bg) +
		st(icon, iconColor, bg, bold) +
		st(name, nameColor, bg, bold && e.kind != entryParent) +
		bgSpaces(maxInt(0, nameW-ansi.StringWidth(name)), bg) +
		bgSpaces(2, bg) +
		st(fmt.Sprintf("%*s", pickerSizeWidth, sizeText), m.pal().muted, bg, false) +
		st(" ", m.pal().muted, bg, false)
	return fitANSI(line, iw, bg)
}
