package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	minTermWidth    = 64
	minTermHeight   = 20
	maxContentWidth = 88

	// logoMinHeight is the smallest terminal height that may show the wordmark.
	logoMinHeight = 26
	logoRows      = 5
	logoHeight    = logoRows + 1 // wordmark plus one blank row

	goalFieldWidth    = 16
	focusPrefixWidth  = 2 // "▌ " on the focused list row, spaces otherwise
	settingLabelWidth = 16
)

// Plain-symbol icons for the home menu and the screen headers. They come
// from common Unicode blocks (ASCII, Geometric Shapes, Dingbats, and
// Miscellaneous Symbols), so they show in almost every terminal without a
// special icon font.
const (
	iconEncode   = "▶"
	iconCut      = "✂"
	iconSettings = "⚙"
	iconHelp     = "?"
	iconQuit     = "✕"
	iconDone     = "✓"
	iconFailed   = "✗"
)

const (
	rowFormat = iota
	rowEncoder
	rowGoal
	rowScale
	rowAudio
	rowTwoPass
	rowOutput
	rowStart

	rowCount
)

const (
	defFormat = iota
	defEncoder
	defScale
	defAudio
	defTwoPass
	defPreset
	defTheme
	defIcons

	defRowCount
)

const (
	cutRowStart = iota
	cutRowEnd
	cutRowOutput
	cutRowGo

	cutRowCount
)

type appState int

const (
	stateHome appState = iota
	stateDefaults
	statePresets
	stateHelp
	stateSettings
	stateCut
	stateEncoding
	stateCanceling
	stateComplete
	stateFailed
)

// jobKind says whether the encoding view and its result belong to an encode
// or to a cut.
type jobKind int

const (
	jobEncode jobKind = iota
	jobCut
)

type statusKind int

const (
	statusNone statusKind = iota
	statusInfo
	statusNotice
	statusError
)

type statusMsg struct {
	kind statusKind
	text string
}

type encodeProgressMsg struct {
	progress EncodeProgress
}

type encodeDoneMsg struct {
	result EncodeResult
}

var settingLabels = [rowCount]string{
	"Format",
	"Encoder",
	"Goal Size (MB)",
	"Scale",
	"Audio Bitrate",
	"2-Pass",
	"Output Path",
	"Start Encode",
}

var defaultLabels = [defRowCount]string{
	"Format",
	"Encoder",
	"Scale",
	"Audio Bitrate",
	"2-Pass",
	"Preset",
	"Theme",
	"Icons",
}

var cutLabels = [cutRowGo]string{
	"Start",
	"End",
	"Output Path",
}

// encodeDefaults holds the choices from the home Settings page. New videos
// start with these values.
type encodeDefaults struct {
	format       string
	encoder      string
	scale        string
	audioBitrate string
	twoPass      bool
}

type model struct {
	media   MediaInfo
	catalog EncoderCatalog

	// picker is non-nil while the video picker is shown.
	picker *pickerState
	// pickForCut makes the picker open the cut screen after a probe.
	pickForCut bool
	// startDir is where the picker opens from the home menu.
	startDir string
	// icons picks the home menu and header icons: iconModeFont draws the
	// T-encode Icons glyphs, iconModePlain draws the plain symbols. It is an
	// app preference, not a video default, and is saved between runs.
	icons string
	// theme is the index into themes; pal returns its palette. It is an app
	// preference, not a video default, and is saved between runs.
	theme int
	// settingsPath is the settings file that keeps the theme and icon mode
	// between runs. An empty path turns saving off.
	settingsPath string
	// settingsNote is set when the settings file cannot be read or written.
	// The Appearance note shows it until a later load or save works.
	settingsNote string
	// defaults are used when a video is opened; defaultsFocus is the selected
	// row on the Settings page.
	defaults      encodeDefaults
	defaultsFocus int
	homeCursor    int
	// presets are the named sets of video defaults; activePreset names the
	// preset in use, or "" when the settings are custom.
	presets      []videoPreset
	activePreset string
	// Presets page state (statePresets).
	presetCursor  int
	presetScroll  int
	presetEditing bool
	presetMsg     string
	presetInput   textinput.Model

	width, height int
	state         appState
	focus         int

	format       string
	encoder      string
	scale        string
	audioBitrate string
	twoPass      bool
	autoOutput   bool

	goalInput      textinput.Model
	outputInput    textinput.Model
	editing        bool
	editRow        int
	editBefore     string
	editAutoBefore bool

	confirmOverwrite bool
	pendingPlan      EncodePlan

	// job tells the progress, completion and failure views which kind of
	// work they show.
	job jobKind

	// cut form (stateCut)
	cutStartInput  textinput.Model
	cutEndInput    textinput.Model
	cutOutputInput textinput.Model
	cutFocus       int
	cutEditing     bool
	cutEditRow     int
	cutEditBefore  string
	pendingCut     *CutPlan
	cutPlan        CutPlan

	progress       progress.Model
	plan           EncodePlan
	result         EncodeResult
	percent        float64
	encodingPass   int
	encodingPasses int
	speed          float64
	outTime        float64
	elapsed        time.Duration
	eta            time.Duration
	hasETA         bool

	events        chan tea.Msg
	encodeCancel  context.CancelFunc
	encodeDone    chan struct{}
	encodeStarted time.Time
	cancelQuit    bool

	status statusMsg
}

func newModel(media MediaInfo, catalog EncoderCatalog) *model {
	goal := textinput.New()
	goal.Prompt = ""
	goal.Placeholder = "blank = CRF"
	goal.CharLimit = 10
	goal.ShowSuggestions = false
	goal.Validate = validateGoalInput
	goal.SetValue("")

	output := textinput.New()
	output.Prompt = ""
	output.CharLimit = 512
	output.ShowSuggestions = false

	cutStart := textinput.New()
	cutStart.Prompt = ""
	cutStart.Placeholder = "blank = " + formatCutClock(0)
	cutStart.CharLimit = 12
	cutStart.ShowSuggestions = false

	cutEnd := textinput.New()
	cutEnd.Prompt = ""
	cutEnd.Placeholder = "blank = " + formatCutClock(0)
	cutEnd.CharLimit = 12
	cutEnd.ShowSuggestions = false

	cutOutput := textinput.New()
	cutOutput.Prompt = ""
	cutOutput.CharLimit = 512
	cutOutput.ShowSuggestions = false

	presetName := textinput.New()
	presetName.Prompt = ""
	presetName.Placeholder = "preset name"
	presetName.CharLimit = 20
	presetName.ShowSuggestions = false

	m := &model{
		catalog:        catalog,
		width:          80,
		height:         24,
		goalInput:      goal,
		outputInput:    output,
		cutStartInput:  cutStart,
		cutEndInput:    cutEnd,
		cutOutputInput: cutOutput,
		presetInput:    presetName,
		autoOutput:     true,
		icons:          defaultIconMode(),
		defaults: encodeDefaults{
			format:       "mp4",
			scale:        "original",
			audioBitrate: "128k",
		},
	}
	m.setTheme(defaultTheme)
	m.defaults.encoder = m.preferredEncoder(m.defaults.format)

	m.progress = progress.New()
	m.progress.Full = '█'
	m.progress.Empty = '░'

	m.adoptMedia(media)
	return m
}

// newHomeModel builds a model that opens on the home page with the main menu.
// startDir is where the video picker opens when the user chooses to encode.
func newHomeModel(catalog EncoderCatalog, startDir string) *model {
	m := newModel(MediaInfo{}, catalog)
	m.state = stateHome
	m.startDir = startDir
	m.media = MediaInfo{}
	m.status = statusMsg{}
	return m
}

// adoptMedia loads a probed video into the form and resets its settings to
// the defaults from the Settings page. It is used for a file given on the
// command line and for a file picked inside the TUI.
func (m *model) adoptMedia(media MediaInfo) {
	d := m.defaults
	if d.format == "" {
		d.format = "mp4"
	}
	if d.scale == "" {
		d.scale = "original"
	}
	if d.audioBitrate == "" {
		d.audioBitrate = "128k"
	}
	m.media = media
	m.state = stateSettings
	m.job = jobEncode
	m.pickForCut = false
	m.focus = rowFormat
	m.format = d.format
	m.scale = d.scale
	m.audioBitrate = d.audioBitrate
	m.twoPass = d.twoPass
	m.editing = false
	m.editRow = 0
	m.confirmOverwrite = false
	m.pendingPlan = EncodePlan{}
	m.goalInput.SetValue("")
	m.goalInput.Blur()
	m.outputInput.Blur()
	m.encoder = d.encoder
	if !m.encoderAvailable(m.format, m.encoder) {
		m.encoder = m.preferredEncoder(m.format)
	}
	if media.InputPath != "" {
		m.startDir = filepath.Dir(media.InputPath)
	}
	m.outputInput.SetValue(autoOutputPath(m.media.InputPath, m.format))
	m.autoOutput = true
	m.status = statusMsg{}
	m.result = EncodeResult{}
	m.plan = EncodePlan{}
	m.percent = 0
	m.speed = 0
	m.outTime = 0
	m.elapsed = 0
	m.eta = 0
	m.hasETA = false
	m.resizeComponents()
}

// adoptCutMedia loads a probed video into the cut form. The cut starts with
// blank times (the whole video) and an output path beside the source.
func (m *model) adoptCutMedia(media MediaInfo) {
	m.media = media
	m.state = stateCut
	m.job = jobCut
	m.pickForCut = false
	m.cutFocus = cutRowStart
	m.cutEditing = false
	m.cutEditRow = 0
	m.editing = false
	m.confirmOverwrite = false
	m.pendingCut = nil
	m.pendingPlan = EncodePlan{}
	m.cutStartInput.SetValue("")
	m.cutStartInput.Placeholder = "blank = " + formatCutClock(0)
	m.cutStartInput.Blur()
	m.cutEndInput.SetValue("")
	m.cutEndInput.Placeholder = "blank = " + formatCutClock(media.Duration)
	m.cutEndInput.Blur()
	m.cutOutputInput.SetValue(autoCutOutputPath(media.InputPath))
	m.cutOutputInput.Blur()
	if media.InputPath != "" {
		m.startDir = filepath.Dir(media.InputPath)
	}
	m.status = statusMsg{}
	m.result = EncodeResult{}
	m.cutPlan = CutPlan{}
	m.plan = EncodePlan{}
	m.percent = 0
	m.speed = 0
	m.outTime = 0
	m.elapsed = 0
	m.eta = 0
	m.hasETA = false
	m.cancelQuit = false
	m.events = nil
	m.resizeComponents()
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeComponents()
		return m, nil
	case probeDoneMsg:
		return m.handleProbeDone(msg)
	case encodeProgressMsg:
		return m.handleProgress(msg)
	case encodeDoneMsg:
		return m.handleDone(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	default:
		if m.picker != nil && m.picker.editing {
			var cmd tea.Cmd
			m.picker.pathInput, cmd = m.picker.pathInput.Update(msg)
			return m, cmd
		}
		if m.state == stateSettings && m.editing {
			return m, m.updateActiveInput(msg)
		}
		if m.state == stateCut && m.cutEditing {
			return m, m.updateCutInput(msg)
		}
		if m.state == statePresets && m.presetEditing {
			var cmd tea.Cmd
			m.presetInput, cmd = m.presetInput.Update(msg)
			return m, cmd
		}
		return m, nil
	}
}

func (m *model) View() tea.View {
	title := m.screen().title
	if title == "" {
		title = "T-encode · " + m.media.FileName
	}
	v := tea.NewView(m.renderScreen())
	v.AltScreen = true
	v.WindowTitle = title
	v.BackgroundColor = m.pal().base
	return v
}

// shutdown stops a running ffmpeg process and waits for its cleanup.
func (m *model) shutdown() {
	if m.encodeCancel != nil {
		m.encodeCancel()
	}
	if m.encodeDone != nil {
		select {
		case <-m.encodeDone:
		case <-time.After(5 * time.Second):
		}
	}
}

// ---------- layout ----------

func (m *model) blockWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	bw := w - 4
	if bw > maxContentWidth {
		bw = maxContentWidth
	}
	if bw < 1 {
		bw = 1
	}
	return bw
}

func (m *model) innerWidth() int {
	iw := m.blockWidth() - 2
	if iw < 1 {
		iw = 1
	}
	return iw
}

func (m *model) valueWidth() int {
	vw := m.innerWidth() - focusPrefixWidth - settingLabelWidth - 2
	if vw < 8 {
		vw = 8
	}
	return vw
}

func (m *model) progressWidth() int {
	pw := m.innerWidth() - 2
	if pw < 10 {
		pw = 10
	}
	return pw
}

func (m *model) resizeComponents() {
	gw := goalFieldWidth - 1
	if gw < 4 {
		gw = 4
	}
	m.goalInput.SetWidth(gw)
	m.goalInput.CursorEnd()

	ow := m.valueWidth() - 1
	if ow < 4 {
		ow = 4
	}
	m.outputInput.SetWidth(ow)
	m.outputInput.CursorEnd()

	m.cutStartInput.SetWidth(gw)
	m.cutStartInput.CursorEnd()
	m.cutEndInput.SetWidth(gw)
	m.cutEndInput.CursorEnd()
	m.cutOutputInput.SetWidth(ow)
	m.cutOutputInput.CursorEnd()

	pnw := m.valueWidth() - 2
	if pnw < 4 {
		pnw = 4
	}
	m.presetInput.SetWidth(pnw)
	m.presetInput.CursorEnd()

	m.progress.SetWidth(m.progressWidth())

	if m.picker != nil {
		pw := m.blockWidth() - 6
		if pw < 8 {
			pw = 8
		}
		m.picker.pathInput.SetWidth(pw)
	}
}

// inputStyleState returns the text styles for an input on background bg.
func (m *model) inputStyleState(bg, text color.Color) textinput.StyleState {
	place := lipgloss.NewStyle().Foreground(m.pal().muted).Background(bg)
	return textinput.StyleState{
		Placeholder: place,
		Suggestion:  place,
		Prompt:      lipgloss.NewStyle().Foreground(m.pal().cyan).Background(bg),
		Text:        lipgloss.NewStyle().Foreground(text).Background(bg),
	}
}

func (m *model) configureInput(ti *textinput.Model) {
	ti.SetStyles(textinput.Styles{
		Focused: m.inputStyleState(m.pal().rowBg, m.pal().bright),
		Blurred: m.inputStyleState(m.pal().base, m.pal().text),
		Cursor: textinput.CursorStyle{
			Color: m.accent(),
			Shape: tea.CursorBlock,
			Blink: true,
		},
	})
}

// ---------- styling helpers ----------

func st(text string, fg, bg color.Color, bold bool) string {
	style := lipgloss.NewStyle().Foreground(fg).Background(bg)
	if bold {
		style = style.Bold(true)
	}
	return style.Render(text)
}

func bgSpaces(n int, bg color.Color) string {
	if n <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", n))
}

// fitANSI truncates or pads a styled string to exactly width visible cells.
func fitANSI(s string, width int, bg color.Color) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > width {
		s = ansi.Truncate(s, width, "…")
	}
	if gap := width - ansi.StringWidth(s); gap > 0 {
		s += bgSpaces(gap, bg)
	}
	return s
}

// centerANSI pads a styled string to width with roughly equal space on both sides.
func centerANSI(s string, width int, bg color.Color) string {
	if width <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw >= width {
		return fitANSI(s, width, bg)
	}
	left := (width - sw) / 2
	right := width - sw - left
	return bgSpaces(left, bg) + s + bgSpaces(right, bg)
}

// joinSides places left and right at the ends of a line of the given width.
func joinSides(left, right string, width int, bg color.Color) string {
	lw := ansi.StringWidth(left)
	rw := ansi.StringWidth(right)
	if lw+rw+1 > width {
		return fitANSI(left, width, bg)
	}
	return left + bgSpaces(width-lw-rw, bg) + right
}

// ellipsizeMiddle shortens plain text by replacing its middle with an ellipsis.
func ellipsizeMiddle(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	runes := []rune(s)
	endBudget := (width - 1) * 3 / 5
	startBudget := width - 1 - endBudget

	var front strings.Builder
	fw := 0
	for _, r := range runes {
		rw := ansi.StringWidth(string(r))
		if fw+rw > startBudget {
			break
		}
		front.WriteRune(r)
		fw += rw
	}
	back := make([]rune, 0, len(runes))
	bw := 0
	for i := len(runes) - 1; i >= 0; i-- {
		rw := ansi.StringWidth(string(runes[i]))
		if bw+rw > endBudget {
			break
		}
		back = append(back, runes[i])
		bw += rw
	}
	for i, j := 0, len(back)-1; i < j; i, j = i+1, j-1 {
		back[i], back[j] = back[j], back[i]
	}
	return front.String() + "…" + string(back)
}

// wrapPlain word-wraps plain text to width display cells.
func wrapPlain(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := ""
		curW := 0
		flush := func() {
			if cur != "" {
				out = append(out, cur)
				cur = ""
				curW = 0
			}
		}
		for _, word := range words {
			pieces := splitWordToWidth(word, width)
			for i, piece := range pieces {
				w := lipgloss.Width(piece)
				if curW == 0 {
					cur, curW = piece, w
					continue
				}
				if i > 0 || curW+1+w > width {
					flush()
					cur, curW = piece, w
				} else {
					cur += " " + piece
					curW += 1 + w
				}
			}
		}
		flush()
	}
	return out
}

func splitWordToWidth(word string, width int) []string {
	if lipgloss.Width(word) <= width {
		return []string{word}
	}
	var (
		out []string
		cur strings.Builder
		cw  int
	)
	for _, r := range word {
		rw := ansi.StringWidth(string(r))
		if cw > 0 && cw+rw > width {
			out = append(out, cur.String())
			cur.Reset()
			cw = 0
		}
		cur.WriteRune(r)
		cw += rw
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		return []string{word}
	}
	return out
}

// centeredNote renders a prefixed, word-wrapped message centered in width.
// It is used for the plan summary, warnings, and status messages under the
// floating panels.
func (m *model) centeredNote(prefix string, prefixColor color.Color, text string, textColor color.Color, width int) []string {
	prefixW := ansi.StringWidth(prefix)
	contentW := width - prefixW
	if contentW < 8 {
		contentW = 8
	}
	parts := wrapPlain(text, contentW)
	lines := make([]string, 0, len(parts))
	for i, part := range parts {
		var line string
		if i == 0 {
			line = st(prefix, prefixColor, m.pal().base, true) + st(part, textColor, m.pal().base, false)
		} else {
			line = st(strings.Repeat(" ", prefixW)+part, textColor, m.pal().base, false)
		}
		lines = append(lines, centerANSI(line, width, m.pal().base))
	}
	return lines
}

// fitNoteGroups keeps as many note lines as fit in budget rows. Later groups
// have higher priority. A group that only partly fits keeps its first lines
// and ends with an ellipsis. Lines are returned in their original order.
func fitNoteGroups(budget, width int, groups ...[]string) []string {
	total := 0
	for _, g := range groups {
		total += len(g)
	}
	if budget <= 0 {
		return nil
	}
	if total <= budget {
		out := make([]string, 0, total)
		for _, g := range groups {
			out = append(out, g...)
		}
		return out
	}

	kept := make([][]string, len(groups))
	remaining := budget
	for i := len(groups) - 1; i >= 0 && remaining > 0; i-- {
		g := groups[i]
		if len(g) == 0 {
			continue
		}
		if len(g) <= remaining {
			kept[i] = g
			remaining -= len(g)
			continue
		}
		part := append([]string(nil), g[:remaining]...)
		if width > 2 {
			part[remaining-1] = ansi.Truncate(part[remaining-1], width-1, "…")
		}
		kept[i] = part
		remaining = 0
	}

	out := make([]string, 0, budget)
	for _, g := range kept {
		out = append(out, g...)
	}
	return out
}

// ---------- input formatting helpers ----------

func validateGoalInput(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return errors.New("Goal Size must be a number, for example 18 or 0.5.")
	}
	if v <= 0 {
		return errors.New("Goal Size must be greater than zero. Leave it blank for CRF mode.")
	}
	if v > maxGoalMB {
		return fmt.Errorf("Goal Size is too large (maximum %s MB).", formatGoalLimit())
	}
	return nil
}

// parseGoalValue returns 0 for a blank field, or the parsed positive size in MB.
func parseGoalValue(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if err := validateGoalInput(raw); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, errors.New("Goal Size must be a number, for example 18 or 0.5.")
	}
	return v, nil
}

func autoOutputPath(inputPath, format string) string {
	base := filepath.Base(inputPath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" {
		name = "video"
	}
	return filepath.Join(filepath.Dir(inputPath), name+"_tencoded."+format)
}

func knownOutputExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".mkv", ".webm":
		return true
	default:
		return false
	}
}

// normalizeOutputExt makes the extension match the selected container format.
func normalizeOutputExt(path, format string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	target := "." + format
	ext := filepath.Ext(path)
	if knownOutputExt(ext) {
		return strings.TrimSuffix(path, ext) + target
	}
	return path + target
}

func hasTrailingSeparator(path string) bool {
	if path == "" {
		return false
	}
	last := path[len(path)-1]
	return last == '/' || last == '\\'
}

func sameFilePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil {
		a = aa
	}
	if errB == nil {
		b = bb
	}
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	if fi, err := os.Stat(a); err == nil {
		if fj, err := os.Stat(b); err == nil {
			return os.SameFile(fi, fj)
		}
	}
	if isCaseInsensitiveFS() {
		return strings.EqualFold(a, b)
	}
	return false
}

func isCaseInsensitiveFS() bool {
	// Windows and macOS use case-insensitive file systems by default.
	return runtime.GOOS == "windows" || runtime.GOOS == "darwin"
}

// ---------- form state ----------

func (m *model) preferredEncoder(format string) string {
	opts := m.catalog.EncodersForFormat(format)
	if len(opts) == 0 {
		return ""
	}
	prefs := []string{"libx264", "libx265"}
	if format == "webm" {
		prefs = []string{"libvpx-vp9"}
	}
	for _, want := range prefs {
		for _, opt := range opts {
			if opt.Name == want {
				return want
			}
		}
	}
	return opts[0].Name
}

// encoderAvailable reports whether name is an encoder for format in the
// installed FFmpeg build.
func (m *model) encoderAvailable(format, name string) bool {
	if name == "" {
		return false
	}
	for _, enc := range m.catalog.EncodersForFormat(format) {
		if enc.Name == name {
			return true
		}
	}
	return false
}

func (m *model) twoPassApplicable() bool {
	goal, err := parseGoalValue(m.goalInput.Value())
	if err != nil || goal <= 0 {
		return false
	}
	return m.encoder == "libx264" || m.encoder == "libx265"
}

func (m *model) applyFormat(newFormat string) {
	if newFormat == m.format {
		return
	}
	wasAuto := m.autoOutput
	m.format = newFormat

	if !m.encoderAvailable(newFormat, m.encoder) {
		m.encoder = m.preferredEncoder(newFormat)
	}

	auto := autoOutputPath(m.media.InputPath, newFormat)
	next := auto
	if !wasAuto {
		next = normalizeOutputExt(m.outputInput.Value(), newFormat)
	}
	m.outputInput.SetValue(next)
	m.autoOutput = sameFilePath(next, auto)
	m.resizeComponents()
}

func (m *model) cycleOption(options []string, current string, delta int) string {
	if len(options) == 0 {
		return current
	}
	idx := 0
	for i, v := range options {
		if v == current {
			idx = i
			break
		}
	}
	idx = (idx + delta) % len(options)
	if idx < 0 {
		idx += len(options)
	}
	return options[idx]
}

func (m *model) moveFocus(delta int) {
	m.clearStatus()
	m.focus = (m.focus + delta) % rowCount
	if m.focus < 0 {
		m.focus += rowCount
	}
}

func (m *model) changeValue(delta int) {
	m.clearStatus()
	switch m.focus {
	case rowFormat:
		m.applyFormat(m.cycleOption(formatOptions, m.format, delta))
	case rowEncoder:
		opts := m.catalog.EncodersForFormat(m.format)
		if len(opts) == 0 {
			return
		}
		idx := 0
		for i, opt := range opts {
			if opt.Name == m.encoder {
				idx = i
				break
			}
		}
		idx = (idx + delta) % len(opts)
		if idx < 0 {
			idx += len(opts)
		}
		m.encoder = opts[idx].Name
	case rowScale:
		m.scale = m.cycleOption(scaleOptions, m.scale, delta)
	case rowAudio:
		m.audioBitrate = m.cycleOption(audioBitrateOptions, m.audioBitrate, delta)
	case rowTwoPass:
		m.twoPass = !m.twoPass
	}
}

func (m *model) activateRow() tea.Cmd {
	m.clearStatus()
	switch m.focus {
	case rowGoal, rowOutput:
		return m.startEdit(m.focus)
	case rowStart:
		return m.requestStart()
	default:
		m.changeValue(1)
		return nil
	}
}

func (m *model) startEdit(row int) tea.Cmd {
	m.editing = true
	m.editRow = row
	m.clearStatus()
	if row == rowGoal {
		m.editBefore = m.goalInput.Value()
		m.configureInput(&m.goalInput)
		m.goalInput.CursorEnd()
		m.resizeComponents()
		return m.goalInput.Focus()
	}
	m.editBefore = m.outputInput.Value()
	m.editAutoBefore = m.autoOutput
	m.configureInput(&m.outputInput)
	m.outputInput.CursorEnd()
	m.resizeComponents()
	return m.outputInput.Focus()
}

func (m *model) updateActiveInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if m.editRow == rowGoal {
		m.goalInput, cmd = m.goalInput.Update(msg)
	} else {
		m.outputInput, cmd = m.outputInput.Update(msg)
	}
	return cmd
}

func (m *model) handleEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case isEnter(msg):
		m.commitEdit()
		return m, nil
	case msg.Code == tea.KeyEscape:
		m.cancelEdit()
		return m, nil
	}
	if m.status.kind == statusError || m.status.kind == statusNotice {
		m.clearStatus()
	}
	return m, m.updateActiveInput(msg)
}

func (m *model) commitEdit() {
	if m.editRow == rowGoal {
		val := strings.TrimSpace(m.goalInput.Value())
		if err := validateGoalInput(val); err != nil {
			m.setStatus(statusError, err.Error())
			return
		}
		m.goalInput.SetValue(val)
		m.goalInput.Blur()
		m.editing = false
		m.clearStatus()
		return
	}

	raw := strings.TrimSpace(m.outputInput.Value())
	if raw == "" {
		m.setStatus(statusError, "Output path cannot be empty. Press Esc to restore the previous path.")
		return
	}
	if hasTrailingSeparator(raw) {
		m.setStatus(statusError, "Output path must include a file name, for example out.mp4.")
		return
	}
	norm := normalizeOutputExt(raw, m.format)
	m.outputInput.SetValue(norm)
	m.autoOutput = sameFilePath(norm, autoOutputPath(m.media.InputPath, m.format))
	m.outputInput.Blur()
	m.editing = false
	if norm != raw {
		m.setStatus(statusNotice, fmt.Sprintf("Output extension set to .%s to match Format.", m.format))
	} else {
		m.clearStatus()
	}
}

func (m *model) cancelEdit() {
	if m.editRow == rowGoal {
		m.goalInput.SetValue(m.editBefore)
	} else {
		m.outputInput.SetValue(m.editBefore)
		m.autoOutput = m.editAutoBefore
	}
	m.goalInput.Blur()
	m.outputInput.Blur()
	m.editing = false
	m.clearStatus()
}

func (m *model) previewConfig(goal float64) EncodeConfig {
	return EncodeConfig{
		InputPath:    m.media.InputPath,
		OutputPath:   m.outputInput.Value(),
		Format:       m.format,
		Encoder:      m.encoder,
		GoalMB:       goal,
		Scale:        m.scale,
		AudioBitrate: m.audioBitrate,
		TwoPass:      m.twoPass,
		Duration:     m.media.Duration,
		HasAudio:     m.media.HasAudio,
	}
}

func (m *model) buildConfig(goal float64, outAbs string) EncodeConfig {
	cfg := m.previewConfig(goal)
	cfg.OutputPath = outAbs
	return cfg
}

// prepareStartPlan validates the form, normalizes the output path, and builds
// the encode plan.
func (m *model) prepareStartPlan() (EncodePlan, error) {
	goal, err := parseGoalValue(m.goalInput.Value())
	if err != nil {
		return EncodePlan{}, err
	}
	rawOut := strings.TrimSpace(m.outputInput.Value())
	if rawOut == "" {
		return EncodePlan{}, errors.New("Output path cannot be empty. Select Output Path and press Enter to edit it.")
	}
	if hasTrailingSeparator(rawOut) {
		return EncodePlan{}, errors.New("Output path must include a file name, for example out.mp4.")
	}
	norm := normalizeOutputExt(rawOut, m.format)
	if norm != m.outputInput.Value() {
		m.outputInput.SetValue(norm)
		m.autoOutput = sameFilePath(norm, autoOutputPath(m.media.InputPath, m.format))
	}
	outAbs, err := filepath.Abs(norm)
	if err != nil {
		return EncodePlan{}, fmt.Errorf("invalid output path: %w", err)
	}
	if err := validateOutputPath(m.media.InputPath, outAbs); err != nil {
		return EncodePlan{}, err
	}
	cfg := m.buildConfig(goal, outAbs)
	plan, err := MakePlan(cfg, m.catalog.Available)
	if err != nil {
		return EncodePlan{}, err
	}
	return plan, nil
}

func validateOutputPath(inputPath, outAbs string) error {
	if sameFilePath(inputPath, outAbs) {
		return errors.New("Output path must be different from the input file.")
	}
	if fi, err := os.Stat(outAbs); err == nil {
		if fi.IsDir() {
			return errors.New("Output path is a folder. Enter a file path instead.")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot access output path: %v", err)
	}
	parent := filepath.Dir(outAbs)
	pfi, err := os.Stat(parent)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("output folder does not exist: %s", parent)
		}
		return fmt.Errorf("cannot access output folder: %v", err)
	}
	if !pfi.IsDir() {
		return fmt.Errorf("output folder is not a directory: %s", parent)
	}
	return nil
}

func (m *model) requestStart() tea.Cmd {
	m.clearStatus()
	plan, err := m.prepareStartPlan()
	if err != nil {
		m.setStatus(statusError, err.Error())
		return nil
	}
	if fi, err := os.Stat(plan.Config.OutputPath); err == nil {
		if fi.IsDir() {
			m.setStatus(statusError, "Output path is a folder. Enter a file path instead.")
			return nil
		}
		m.pendingPlan = plan
		m.confirmOverwrite = true
		return nil
	} else if !os.IsNotExist(err) {
		m.setStatus(statusError, fmt.Sprintf("Cannot access the output path: %v", err))
		return nil
	}
	return m.beginEncode(plan)
}

func (m *model) confirmOverwriteAndStart() tea.Cmd {
	m.confirmOverwrite = false
	if m.pendingCut != nil {
		plan := *m.pendingCut
		m.pendingCut = nil
		if err := os.Remove(plan.Config.OutputPath); err != nil && !os.IsNotExist(err) {
			m.setStatus(statusError, fmt.Sprintf("Could not overwrite the existing output: %v", err))
			return nil
		}
		return m.beginCut(plan)
	}
	plan := m.pendingPlan
	if plan.Config.OutputPath == "" {
		m.setStatus(statusError, "No encode is waiting to start. Press Enter on Start Encode again.")
		return nil
	}
	if err := os.Remove(plan.Config.OutputPath); err != nil && !os.IsNotExist(err) {
		m.setStatus(statusError, fmt.Sprintf("Could not overwrite the existing output: %v", err))
		return nil
	}
	return m.beginEncode(plan)
}

func (m *model) beginEncode(plan EncodePlan) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan tea.Msg, 64)
	doneCh := make(chan struct{})

	m.state = stateEncoding
	m.job = jobEncode
	m.editing = false
	m.confirmOverwrite = false
	m.plan = plan
	m.result = EncodeResult{}
	m.events = events
	m.encodeCancel = cancel
	m.encodeDone = doneCh
	m.encodeStarted = time.Now()
	m.cancelQuit = false
	m.percent = 0
	m.encodingPass = 1
	m.encodingPasses = plan.Passes
	m.speed = 0
	m.outTime = 0
	m.elapsed = 0
	m.eta = 0
	m.hasETA = false
	m.clearStatus()
	m.goalInput.Blur()
	m.outputInput.Blur()
	m.progress.SetWidth(m.progressWidth())

	return startEncodeCmd(ctx, plan, events, doneCh)
}

func startEncodeCmd(ctx context.Context, plan EncodePlan, events chan tea.Msg, doneCh chan struct{}) tea.Cmd {
	return func() tea.Msg {
		go func() {
			defer close(doneCh)
			defer close(events)
			res := ExecuteEncode(ctx, plan, func(p EncodeProgress) {
				select {
				case events <- encodeProgressMsg{progress: p}:
				default:
					// Keep the UI responsive if the event buffer is full.
				}
			})
			events <- encodeDoneMsg{result: res}
		}()
		return <-events
	}
}

// beginCut starts a stream-copy cut and reuses the encoding progress view.
func (m *model) beginCut(plan CutPlan) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan tea.Msg, 64)
	doneCh := make(chan struct{})

	m.state = stateEncoding
	m.job = jobCut
	m.cutEditing = false
	m.editing = false
	m.confirmOverwrite = false
	m.pendingCut = nil
	m.cutPlan = plan
	m.plan = EncodePlan{}
	m.result = EncodeResult{}
	m.events = events
	m.encodeCancel = cancel
	m.encodeDone = doneCh
	m.encodeStarted = time.Now()
	m.cancelQuit = false
	m.percent = 0
	m.encodingPass = 1
	m.encodingPasses = 1
	m.speed = 0
	m.outTime = 0
	m.elapsed = 0
	m.eta = 0
	m.hasETA = false
	m.clearStatus()
	m.cutStartInput.Blur()
	m.cutEndInput.Blur()
	m.cutOutputInput.Blur()
	m.progress.SetWidth(m.progressWidth())

	return startCutCmd(ctx, plan, events, doneCh)
}

func startCutCmd(ctx context.Context, plan CutPlan, events chan tea.Msg, doneCh chan struct{}) tea.Cmd {
	return func() tea.Msg {
		go func() {
			defer close(doneCh)
			defer close(events)
			res := ExecuteCut(ctx, plan, func(p EncodeProgress) {
				select {
				case events <- encodeProgressMsg{progress: p}:
				default:
					// Keep the UI responsive if the event buffer is full.
				}
			})
			events <- encodeDoneMsg{result: res}
		}()
		return <-events
	}
}

func waitEncodeEvent(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (m *model) handleProgress(msg encodeProgressMsg) (tea.Model, tea.Cmd) {
	if m.state != stateEncoding && m.state != stateCanceling {
		return m, nil
	}
	p := msg.progress
	m.encodingPass = p.Pass
	m.encodingPasses = p.Passes
	m.percent = clamp01(p.Fraction)
	m.outTime = p.OutTime
	m.speed = p.Speed
	m.elapsed = time.Since(m.encodeStarted)
	if p.Speed > 0 {
		weights := m.plan.Weights
		if m.job == jobCut {
			weights = []float64{1}
		}
		m.eta, m.hasETA = estimateRemaining(p.Duration, p.OutTime, p.Speed, p.Pass, weights)
	} else {
		m.hasETA = false
	}
	if m.events == nil {
		return m, nil
	}
	return m, waitEncodeEvent(m.events)
}

func (m *model) handleDone(msg encodeDoneMsg) (tea.Model, tea.Cmd) {
	if m.state != stateEncoding && m.state != stateCanceling {
		return m, nil
	}
	res := msg.result
	m.events = nil
	m.encodeCancel = nil

	if res.Success {
		m.state = stateComplete
		m.result = res
		m.percent = 1
		m.elapsed = res.Elapsed
		m.hasETA = false
		m.cancelQuit = false
		return m, nil
	}
	if res.Canceled {
		if m.cancelQuit {
			m.cancelQuit = false
			return m, tea.Quit
		}
		m.result = res
		if m.job == jobCut {
			m.state = stateCut
			if res.CleanupErr != nil {
				m.setStatus(statusError, fmt.Sprintf("Cut canceled, but the partial output could not be removed: %v", res.CleanupErr))
			} else {
				m.setStatus(statusInfo, "Cut canceled. Partial output was removed.")
			}
			return m, nil
		}
		m.state = stateSettings
		if res.CleanupErr != nil {
			m.setStatus(statusError, fmt.Sprintf("Encoding canceled, but the partial output could not be removed: %v", res.CleanupErr))
		} else {
			m.setStatus(statusInfo, "Encoding canceled. Partial output was removed.")
		}
		return m, nil
	}
	m.state = stateFailed
	m.result = res
	m.cancelQuit = false
	return m, nil
}

func (m *model) requestCancel(quitAfter bool) tea.Cmd {
	if m.state != stateEncoding {
		return nil
	}
	m.state = stateCanceling
	m.cancelQuit = quitAfter || m.cancelQuit
	if m.encodeCancel != nil {
		m.encodeCancel()
	}
	return nil
}

func (m *model) returnToSettings() {
	m.state = stateSettings
	m.editing = false
	m.confirmOverwrite = false
	m.pendingPlan = EncodePlan{}
	m.events = nil
	m.cancelQuit = false
	m.clearStatus()
	m.goalInput.Blur()
	m.outputInput.Blur()
}

// returnToCut goes back to the cut form with the chosen times and output kept.
func (m *model) returnToCut() {
	m.state = stateCut
	m.cutEditing = false
	m.confirmOverwrite = false
	m.pendingCut = nil
	m.events = nil
	m.cancelQuit = false
	m.clearStatus()
	m.cutStartInput.Blur()
	m.cutEndInput.Blur()
	m.cutOutputInput.Blur()
}

func (m *model) setStatus(kind statusKind, text string) {
	m.status = statusMsg{kind: kind, text: text}
}

func (m *model) clearStatus() {
	m.status = statusMsg{}
}

// ---------- key handling ----------

func isPlainLetter(msg tea.KeyPressMsg, letter string) bool {
	return msg.Text != "" && strings.EqualFold(msg.Text, letter)
}

func isEnter(msg tea.KeyPressMsg) bool {
	return msg.Code == tea.KeyEnter || msg.Code == tea.KeyKpEnter
}

func isCtrlC(msg tea.KeyPressMsg) bool {
	return (msg.Code == 'c' && msg.Mod.Contains(tea.ModCtrl)) || msg.String() == "ctrl+c"
}

func (m *model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.picker != nil {
		return m.handlePickerKey(msg)
	}
	switch m.state {
	case stateHome:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handleHomeKey(msg)
	case stateDefaults:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handleDefaultsKey(msg)
	case statePresets:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handlePresetsKey(msg)
	case stateHelp:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handleHelpKey(msg)
	case stateSettings:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handleSettingsKey(msg)
	case stateCut:
		if isCtrlC(msg) {
			return m, tea.Quit
		}
		return m.handleCutKey(msg)
	case stateEncoding:
		if isCtrlC(msg) {
			return m, m.requestCancel(true)
		}
		if isPlainLetter(msg, "c") {
			return m, m.requestCancel(false)
		}
		return m, nil
	case stateCanceling:
		if isCtrlC(msg) {
			m.cancelQuit = true
		}
		return m, nil
	case stateComplete, stateFailed:
		if isCtrlC(msg) || isPlainLetter(msg, "q") {
			return m, tea.Quit
		}
		if msg.Code == tea.KeyEscape {
			m.goHome()
			return m, nil
		}
		if isPlainLetter(msg, "r") {
			if m.job == jobCut {
				m.returnToCut()
			} else {
				m.returnToSettings()
			}
		}
		return m, nil
	default:
		return m, nil
	}
}

// goHome shows the home page again and clears temporary screen state.
func (m *model) goHome() {
	m.picker = nil
	m.pickForCut = false
	m.state = stateHome
	m.job = jobEncode
	m.homeCursor = 0
	m.editing = false
	m.cutEditing = false
	m.confirmOverwrite = false
	m.pendingPlan = EncodePlan{}
	m.pendingCut = nil
	m.status = statusMsg{}
	m.goalInput.Blur()
	m.outputInput.Blur()
	m.cutStartInput.Blur()
	m.cutEndInput.Blur()
	m.cutOutputInput.Blur()
	m.resetPresetPage()
}

func (m *model) handleHomeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Code == tea.KeyUp:
		m.homeCursor = (m.homeCursor - 1 + len(homeItems)) % len(homeItems)
	case msg.Code == tea.KeyDown:
		m.homeCursor = (m.homeCursor + 1) % len(homeItems)
	case isEnter(msg):
		return m, m.activateHomeItem()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) activateHomeItem() tea.Cmd {
	switch m.homeCursor {
	case 0:
		m.openPicker()
	case 1:
		m.openPickerForCut()
	case 2:
		m.state = stateDefaults
		m.defaultsFocus = 0
		m.status = statusMsg{}
	case 3:
		m.state = stateHelp
		m.status = statusMsg{}
	case 4:
		return tea.Quit
	}
	return nil
}

// openPicker shows the video picker at the remembered start folder.
func (m *model) openPicker() {
	m.pickForCut = false
	m.picker = m.newPickerState(m.startDir)
	m.status = statusMsg{}
	m.resizeComponents()
}

// openPickerForCut shows the picker; the chosen video opens the cut screen.
func (m *model) openPickerForCut() {
	m.openPicker()
	m.pickForCut = true
}

func (m *model) handleDefaultsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Code == tea.KeyUp:
		m.defaultsFocus = (m.defaultsFocus - 1 + defRowCount) % defRowCount
	case msg.Code == tea.KeyDown:
		m.defaultsFocus = (m.defaultsFocus + 1) % defRowCount
	case msg.Code == tea.KeyLeft:
		m.cycleDefaults(-1)
	case msg.Code == tea.KeyRight:
		m.cycleDefaults(1)
	case isEnter(msg):
		if m.defaultsFocus == defPreset {
			m.openPresets()
		}
	case msg.Code == tea.KeyEscape:
		m.goHome()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) handleHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Code == tea.KeyEscape:
		m.goHome()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) handleSettingsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirmOverwrite {
		switch {
		case isPlainLetter(msg, "y"):
			return m, m.confirmOverwriteAndStart()
		case isPlainLetter(msg, "n") || msg.Code == tea.KeyEscape:
			m.confirmOverwrite = false
			m.pendingPlan = EncodePlan{}
			m.setStatus(statusInfo, "Overwrite canceled. Choose another Output Path, or press Enter on Start Encode to confirm again.")
		case isPlainLetter(msg, "q"):
			return m, tea.Quit
		}
		return m, nil
	}
	if m.editing {
		return m.handleEditKey(msg)
	}

	switch {
	case msg.Code == tea.KeyUp:
		m.moveFocus(-1)
	case msg.Code == tea.KeyDown:
		m.moveFocus(1)
	case msg.Code == tea.KeyLeft:
		m.changeValue(-1)
	case msg.Code == tea.KeyRight:
		m.changeValue(1)
	case isEnter(msg):
		return m, m.activateRow()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	case msg.Code == tea.KeyEscape:
		m.goHome()
	}
	return m, nil
}

// ---------- cut form ----------

func (m *model) handleCutKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirmOverwrite {
		switch {
		case isPlainLetter(msg, "y"):
			return m, m.confirmOverwriteAndStart()
		case isPlainLetter(msg, "n") || msg.Code == tea.KeyEscape:
			m.confirmOverwrite = false
			m.pendingCut = nil
			m.setStatus(statusInfo, "Overwrite canceled. Choose another Output Path, or press Enter on Start Cut to confirm again.")
		case isPlainLetter(msg, "q"):
			return m, tea.Quit
		}
		return m, nil
	}
	if m.cutEditing {
		return m.handleCutEditKey(msg)
	}

	switch {
	case msg.Code == tea.KeyUp:
		m.clearStatus()
		m.cutFocus = (m.cutFocus - 1 + cutRowCount) % cutRowCount
	case msg.Code == tea.KeyDown:
		m.clearStatus()
		m.cutFocus = (m.cutFocus + 1) % cutRowCount
	case isEnter(msg):
		return m, m.activateCutRow()
	case msg.Code == tea.KeyEscape:
		m.goHome()
	case isPlainLetter(msg, "q"):
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) activateCutRow() tea.Cmd {
	m.clearStatus()
	switch m.cutFocus {
	case cutRowStart, cutRowEnd, cutRowOutput:
		return m.startCutEdit(m.cutFocus)
	case cutRowGo:
		return m.requestStartCut()
	}
	return nil
}

func (m *model) cutInput(row int) *textinput.Model {
	switch row {
	case cutRowStart:
		return &m.cutStartInput
	case cutRowEnd:
		return &m.cutEndInput
	default:
		return &m.cutOutputInput
	}
}

func (m *model) startCutEdit(row int) tea.Cmd {
	m.cutEditing = true
	m.cutEditRow = row
	m.clearStatus()
	ti := m.cutInput(row)
	m.cutEditBefore = ti.Value()
	m.configureInput(ti)
	ti.CursorEnd()
	m.resizeComponents()
	return ti.Focus()
}

func (m *model) updateCutInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	ti := m.cutInput(m.cutEditRow)
	*ti, cmd = ti.Update(msg)
	return cmd
}

func (m *model) handleCutEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case isEnter(msg):
		m.commitCutEdit()
		return m, nil
	case msg.Code == tea.KeyEscape:
		m.cancelCutEdit()
		return m, nil
	}
	if m.status.kind == statusError || m.status.kind == statusNotice {
		m.clearStatus()
	}
	return m, m.updateCutInput(msg)
}

func (m *model) commitCutEdit() {
	ti := m.cutInput(m.cutEditRow)
	raw := strings.TrimSpace(ti.Value())
	if m.cutEditRow == cutRowOutput {
		if raw == "" {
			m.setStatus(statusError, "Output path cannot be empty. Press Esc to restore the previous path.")
			return
		}
		if hasTrailingSeparator(raw) {
			m.setStatus(statusError, "Output path must include a file name, for example clip.mp4.")
			return
		}
		srcExt := sourceCutExt(m.media.InputPath)
		norm := normalizeCutOutputExt(raw, srcExt)
		ti.SetValue(norm)
		ti.Blur()
		m.cutEditing = false
		if norm != raw {
			m.setStatus(statusNotice, fmt.Sprintf("Output extension set to %s to match the input.", srcExt))
		} else {
			m.clearStatus()
		}
		return
	}

	// Start or End: keep the field open when the time is not valid.
	startRaw := m.cutStartInput.Value()
	endRaw := m.cutEndInput.Value()
	if m.cutEditRow == cutRowStart {
		startRaw = raw
	} else {
		endRaw = raw
	}
	if _, _, err := parseCutRange(startRaw, endRaw, m.media.Duration); err != nil {
		m.setStatus(statusError, err.Error())
		return
	}
	ti.SetValue(raw)
	ti.Blur()
	m.cutEditing = false
	m.clearStatus()
}

func (m *model) cancelCutEdit() {
	ti := m.cutInput(m.cutEditRow)
	ti.SetValue(m.cutEditBefore)
	ti.Blur()
	m.cutEditing = false
	m.clearStatus()
}

// prepareCutPlan validates the cut form and builds the cut job.
func (m *model) prepareCutPlan() (CutPlan, error) {
	rawStart := strings.TrimSpace(m.cutStartInput.Value())
	rawEnd := strings.TrimSpace(m.cutEndInput.Value())
	if rawStart == "" && rawEnd == "" {
		return CutPlan{}, errors.New("Set Start or End first, then press Enter on Start Cut.")
	}
	start, end, err := parseCutRange(rawStart, rawEnd, m.media.Duration)
	if err != nil {
		return CutPlan{}, err
	}
	rawOut := strings.TrimSpace(m.cutOutputInput.Value())
	if rawOut == "" {
		return CutPlan{}, errors.New("Output path cannot be empty. Select Output Path and press Enter to edit it.")
	}
	if hasTrailingSeparator(rawOut) {
		return CutPlan{}, errors.New("Output path must include a file name, for example clip.mp4.")
	}
	norm := normalizeCutOutputExt(rawOut, sourceCutExt(m.media.InputPath))
	if norm != m.cutOutputInput.Value() {
		m.cutOutputInput.SetValue(norm)
	}
	// A relative Output Path lands beside the source video, not in whatever
	// folder T-encode was started from.
	outPath := norm
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(filepath.Dir(m.media.InputPath), outPath)
	}
	outAbs, err := filepath.Abs(outPath)
	if err != nil {
		return CutPlan{}, fmt.Errorf("invalid output path: %w", err)
	}
	if err := validateOutputPath(m.media.InputPath, outAbs); err != nil {
		return CutPlan{}, err
	}
	return MakeCutPlan(CutConfig{
		InputPath:      m.media.InputPath,
		OutputPath:     outAbs,
		Start:          start,
		End:            end,
		SourceDuration: m.media.Duration,
		VideoCodec:     m.media.VideoCodec,
	})
}

func (m *model) requestStartCut() tea.Cmd {
	m.clearStatus()
	plan, err := m.prepareCutPlan()
	if err != nil {
		m.setStatus(statusError, err.Error())
		return nil
	}
	if fi, err := os.Stat(plan.Config.OutputPath); err == nil {
		if fi.IsDir() {
			m.setStatus(statusError, "Output path is a folder. Enter a file path instead.")
			return nil
		}
		m.pendingCut = &plan
		m.confirmOverwrite = true
		return nil
	} else if !os.IsNotExist(err) {
		m.setStatus(statusError, fmt.Sprintf("Cannot access the output path: %v", err))
		return nil
	}
	return m.beginCut(plan)
}

// ---------- rendering: screen and footer ----------

// logoGlyphs is a 5-row block font for the "T-encode" wordmark.
var logoGlyphs = map[rune][5]string{
	't': {"█████", "  █  ", "  █  ", "  █  ", "  █  "},
	'-': {"     ", "     ", " ███ ", "     ", "     "},
	'e': {"█████", "█    ", "████ ", "█    ", "█████"},
	'n': {"█   █", "██  █", "█ █ █", "█  ██", "█   █"},
	'c': {" ███ ", "█   █", "█    ", "█   █", " ███ "},
	'o': {" ███ ", "█   █", "█   █", "█   █", " ███ "},
	'd': {"████ ", "█   █", "█   █", "█   █", "████ "},
}

func buildLogo() [logoRows]string {
	var rows [logoRows]string
	for r := 0; r < logoRows; r++ {
		parts := make([]string, 0, 8)
		for _, ch := range "t-encode" {
			parts = append(parts, logoGlyphs[ch][r])
		}
		rows[r] = strings.Join(parts, " ")
	}
	return rows
}

func (m *model) renderScreen() string {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	bodyRows := h - 2
	if bodyRows < 1 {
		bodyRows = 1
	}

	top := m.renderHeader(w)
	bottom := m.renderHintBar(w)

	var content []string
	if w < minTermWidth || h < minTermHeight {
		content = m.tooSmallContent()
	} else if m.picker != nil {
		content = m.renderPickerView()
	} else {
		switch m.state {
		case stateHome:
			content = m.renderHomeView()
		case stateDefaults:
			content = m.renderDefaultsView()
		case statePresets:
			content = m.renderPresetsView()
		case stateHelp:
			content = m.renderHelpView()
		case stateSettings:
			if m.confirmOverwrite {
				content = m.renderConfirmView()
			} else {
				content = m.renderSettingsView()
			}
		case stateCut:
			if m.confirmOverwrite {
				content = m.renderConfirmView()
			} else {
				content = m.renderCutView()
			}
		case stateEncoding, stateCanceling:
			content = m.renderEncodingView()
		case stateComplete:
			content = m.renderCompleteView()
		case stateFailed:
			content = m.renderFailedView()
		}
	}
	body := m.renderEditorBody(content, w, bodyRows)
	return top + "\n" + body + "\n" + bottom
}

func (m *model) tooSmallContent() []string {
	bw := m.blockWidth()
	return []string{
		centerANSI(st("Terminal too small", m.pal().yellow, m.pal().base, true), bw, m.pal().base),
		fitANSI("", bw, m.pal().base),
		centerANSI(st(fmt.Sprintf("Resize to at least %d × %d", minTermWidth, minTermHeight), m.pal().muted, m.pal().base, false), bw, m.pal().base),
	}
}

// renderEditorBody centers content vertically inside the body area and pads
// each row to the full terminal width.
func (m *model) renderEditorBody(content []string, w, bodyRows int) string {
	bw := m.blockWidth()
	if bw > w-2 {
		bw = w - 2
	}
	if bw < 1 {
		bw = 1
	}
	left := (w - bw) / 2
	if left < 1 {
		left = 1
	}
	right := w - bw - left
	if right < 0 {
		right = 0
	}
	top := 0
	if len(content) < bodyRows {
		top = (bodyRows - len(content)) / 2
	}
	prefix := bgSpaces(left, m.pal().base)

	var b strings.Builder
	for i := 0; i < bodyRows; i++ {
		idx := i - top
		if idx < 0 || idx >= len(content) {
			b.WriteString(bgSpaces(w, m.pal().base))
			b.WriteByte('\n')
			continue
		}
		line := content[idx]
		if ansi.StringWidth(line) > bw {
			line = ansi.Truncate(line, bw, "…")
		}
		b.WriteString(prefix)
		b.WriteString(line)
		if gap := bw - ansi.StringWidth(line); gap > 0 {
			b.WriteString(bgSpaces(gap, m.pal().base))
		}
		b.WriteString(bgSpaces(right, m.pal().base))
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// editorBodyRows is the number of rows between the header and hint bar.
func (m *model) editorBodyRows() int {
	n := m.height - 2
	if n < 1 {
		n = 1
	}
	return n
}

// useLogo reports whether the wordmark fits above content of fixedRows lines
// (compact header, blank row, panels, and notes, without the wordmark).
func (m *model) useLogo(fixedRows, bodyRows int) bool {
	return m.height >= logoMinHeight && fixedRows+logoHeight <= bodyRows
}

// logoLines returns the centered gradient wordmark rows.
func (m *model) logoLines(bw int) []string {
	logo := buildLogo()
	colors := m.pal().logoRowColors()
	lines := make([]string, 0, logoRows)
	for i, row := range logo {
		lines = append(lines, centerANSI(st(row, colors[i], m.pal().base, true), bw, m.pal().base))
	}
	return lines
}

// pageHeader returns the optional wordmark, a title, and a subtitle, centered.
func (m *model) pageHeader(withLogo bool, title, subtitle string) []string {
	bw := m.blockWidth()
	lines := make([]string, 0, logoHeight+2)
	if withLogo {
		lines = append(lines, m.logoLines(bw)...)
		lines = append(lines, fitANSI("", bw, m.pal().base))
	}
	if title != "" {
		lines = append(lines, centerANSI(st(ellipsizeMiddle(title, bw), m.pal().bright, m.pal().base, true), bw, m.pal().base))
	}
	if subtitle != "" {
		lines = append(lines, centerANSI(st(ellipsizeMiddle(subtitle, bw), m.pal().muted, m.pal().base, false), bw, m.pal().base))
	}
	return lines
}

// dashboardHeader returns the video file name and metadata, with the gradient
// wordmark above them when withLogo is true.
func (m *model) dashboardHeader(withLogo bool) []string {
	fpsPart := "fps n/a"
	if m.media.FPS > 0 {
		fpsPart = formatFPS(m.media.FPS) + " fps"
	}
	audioPart := "no audio"
	if m.media.HasAudio {
		audioPart = "audio"
		if m.media.AudioCodec != "" {
			audioPart += " " + m.media.AudioCodec
		}
	}
	meta := fmt.Sprintf("%s · %s · %d×%d · %s · %s",
		formatBytes(m.media.SizeBytes),
		formatClock(m.media.Duration),
		m.media.Width,
		m.media.Height,
		fpsPart,
		audioPart,
	)
	return m.pageHeader(withLogo, m.media.FileName, meta)
}

// renderHeader draws the top bar: the T-encode wordmark and current section on
// the left, the position and state badge on the right.
func (m *model) renderHeader(width int) string {
	bg := m.pal().mantle
	meta := m.screen()
	badge, badgeColor := m.stateBadge()
	_, right := m.footerSpec()

	// The brand keeps its blue; the section icon and name carry the accent
	// color of the current screen.
	left := st(" T-encode ", m.pal().blue, bg, true) + st("· ", m.pal().muted, bg, false)
	if icon := m.iconText(meta.style); icon != "" {
		left += st(icon, m.pal().accent(meta.style.accent), bg, !m.useIconFont()) + bgSpaces(1, bg)
	}
	left += st(meta.section+" ", m.pal().accent(meta.style.accent), bg, false)
	r := ""
	if right != "" {
		r += st(right, m.pal().muted, bg, false)
	}
	r += st("● "+badge, badgeColor, bg, true) + bgSpaces(2, bg)
	return fitANSI(joinSides(left, r, width, bg), width, bg)
}

// renderHintBar draws the contextual key hints on the bottom row.
func (m *model) renderHintBar(width int) string {
	if width <= 0 {
		return ""
	}
	hints, _ := m.footerSpec()
	bg := m.pal().mantle
	keyStyle := lipgloss.NewStyle().Background(bg).Foreground(m.accent()).Bold(true)
	bracketStyle := lipgloss.NewStyle().Background(bg).Foreground(m.pal().subtle)
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(m.pal().dim)

	var b strings.Builder
	b.WriteString(bgSpaces(1, bg))
	used := 1
	for i, h := range hints {
		var hb strings.Builder
		if h.key != "" {
			hb.WriteString(bracketStyle.Render("["))
			hb.WriteString(keyStyle.Render(h.key))
			hb.WriteString(bracketStyle.Render("]"))
			hb.WriteString(labelStyle.Render(" " + h.label))
		} else {
			hb.WriteString(labelStyle.Render(h.label))
		}
		hint := hb.String()
		hw := ansi.StringWidth(hint)
		sep := 0
		if i > 0 {
			sep = 2
		}
		// Drop a hint that does not fit instead of cutting it in half.
		if used+sep+hw > width {
			break
		}
		if sep > 0 {
			b.WriteString(bgSpaces(sep, bg))
		}
		b.WriteString(hint)
		used += sep + hw
	}
	out := b.String()
	if gap := width - used; gap > 0 {
		out += bgSpaces(gap, bg)
	}
	return out
}

// iconStyle pairs an icon with its accent slot. icon is the plain symbol
// shown in Plain symbols mode; glyph is the T-encode Icons character shown in
// Icon font mode. The home menu and the screen metadata share these values,
// so a screen's icon and color stay the same everywhere. The slot, not a
// fixed color, lets the accent follow the active theme.
type iconStyle struct {
	icon   string
	glyph  string
	accent accentKey
}

var (
	styleHome     = iconStyle{accent: accentBlue}
	styleEncode   = iconStyle{icon: iconEncode, glyph: iconFontEncode, accent: accentBlue}
	styleCut      = iconStyle{icon: iconCut, glyph: iconFontCut, accent: accentYellow}
	styleSettings = iconStyle{icon: iconSettings, glyph: iconFontSettings, accent: accentPurple}
	styleHelp     = iconStyle{icon: iconHelp, glyph: iconFontHelp, accent: accentCyan}
	styleQuit     = iconStyle{icon: iconQuit, glyph: iconFontQuit, accent: accentRed}
	styleDone     = iconStyle{icon: iconDone, accent: accentGreen}
	styleFailed   = iconStyle{icon: iconFailed, accent: accentRed}
)

// screenMeta is what the top bar, the accent, and the window title need to
// know about the current screen. An empty title keeps the default
// "T-encode · <file name>" window title.
type screenMeta struct {
	section string
	style   iconStyle
	title   string
}

// screen returns the metadata of the current screen. The overwrite question
// is a warning overlay, so it uses the yellow accent on any screen.
func (m *model) screen() screenMeta {
	meta := m.screenFor()
	if m.confirmOverwrite {
		meta.style.accent = accentYellow
	}
	return meta
}

// screenFor maps the current state, job and picker mode to the screen
// metadata: blue for home and encode, yellow for cut, purple for the
// Settings page, cyan for help, green for complete and red for failed.
func (m *model) screenFor() screenMeta {
	if m.picker != nil {
		if m.pickForCut {
			return screenMeta{"open video", styleCut, "T-encode · open video"}
		}
		return screenMeta{"open video", styleEncode, "T-encode · open video"}
	}
	switch m.state {
	case stateHome:
		return screenMeta{"home", styleHome, "T-encode"}
	case stateDefaults:
		return screenMeta{"settings", styleSettings, "T-encode · settings"}
	case statePresets:
		return screenMeta{"presets", styleSettings, "T-encode · presets"}
	case stateHelp:
		return screenMeta{"help", styleHelp, "T-encode · help"}
	case stateCut:
		return screenMeta{"cut", styleCut, "T-encode · cut"}
	case stateEncoding, stateCanceling:
		if m.job == jobCut {
			return screenMeta{"cutting", styleCut, ""}
		}
		return screenMeta{"encoding", styleEncode, ""}
	case stateComplete:
		return screenMeta{"complete", styleDone, ""}
	case stateFailed:
		return screenMeta{"failed", styleFailed, ""}
	default: // stateSettings: the encode screen
		return screenMeta{"encode", styleEncode, ""}
	}
}

// accent returns the one accent color of the current screen.
func (m *model) accent() color.Color {
	return m.pal().accent(m.screen().style.accent)
}

// useIconFont reports whether the Icons setting draws the icon-font glyphs.
func (m *model) useIconFont() bool {
	return m.icons == iconModeFont
}

// iconText returns the icon a style draws: the icon-font glyph in Icon font
// mode when the style has one, the plain symbol otherwise.
func (m *model) iconText(s iconStyle) string {
	if m.useIconFont() && s.glyph != "" {
		return s.glyph
	}
	return s.icon
}

func (m *model) stateBadge() (string, color.Color) {
	acc := m.accent()
	if m.picker != nil {
		switch {
		case m.picker.probing:
			return "OPENING", acc
		case m.picker.editing:
			return "EDITING", acc
		default:
			return "READY", acc
		}
	}
	switch m.state {
	case stateSettings:
		if m.confirmOverwrite {
			return "CONFIRM", m.pal().yellow
		}
		if m.editing {
			return "EDITING", acc
		}
		return "READY", acc
	case stateCut:
		if m.confirmOverwrite {
			return "CONFIRM", m.pal().yellow
		}
		if m.cutEditing {
			return "EDITING", acc
		}
		return "READY", acc
	case statePresets:
		if m.presetEditing {
			return "EDITING", acc
		}
		return "READY", acc
	case stateEncoding:
		if m.job == jobCut {
			return "CUTTING", acc
		}
		return "ENCODING", acc
	case stateCanceling:
		return "CANCELING", m.pal().orange
	case stateComplete:
		return "COMPLETE", m.pal().green
	case stateFailed:
		return "FAILED", m.pal().red
	default:
		return "READY", acc
	}
}

type footerHint struct {
	key   string
	label string
}

func (m *model) footerSpec() (hints []footerHint, right string) {
	if m.picker != nil {
		ps := m.picker
		switch {
		case ps.editing:
			return []footerHint{{"enter", "open"}, {"esc", "cancel"}, {"←/→", "cursor"}, {"ctrl+c", "quit"}}, " path "
		case ps.probing:
			return []footerHint{{"esc", "cancel"}, {"q", "quit"}}, " opening "
		default:
			pos := " 0/0 "
			if len(ps.entries) > 0 {
				pos = fmt.Sprintf(" %d/%d ", ps.cursor+1, len(ps.entries))
			}
			return []footerHint{{"↑/↓", "move"}, {"←", "parent"}, {"enter", "open"}, {"/", "path"}, {"esc", "back"}, {"q", "quit"}}, pos
		}
	}
	pos := fmt.Sprintf(" %d/%d ", m.focus+1, rowCount)
	switch m.state {
	case stateHome:
		return []footerHint{{"↑/↓", "move"}, {"enter", "open"}, {"q", "quit"}}, ""
	case stateDefaults:
		dpos := fmt.Sprintf(" %d/%d ", m.defaultsFocus+1, defRowCount)
		if m.defaultsFocus == defPreset {
			return []footerHint{{"↑/↓", "move"}, {"←/→", "change"}, {"enter", "presets"}, {"esc", "back"}, {"q", "quit"}}, dpos
		}
		return []footerHint{{"↑/↓", "move"}, {"←/→", "change"}, {"esc", "back"}, {"q", "quit"}}, dpos
	case statePresets:
		rows := m.presetRows()
		cur := m.presetCursor
		if cur < 0 {
			cur = 0
		}
		if cur >= len(rows) {
			cur = len(rows) - 1
		}
		if m.presetEditing {
			return []footerHint{{"enter", "save"}, {"esc", "cancel"}, {"←/→", "cursor"}, {"ctrl+c", "quit"}}, " name "
		}
		return []footerHint{{"↑/↓", "move"}, {"enter", "select"}, {"esc", "back"}, {"q", "quit"}}, fmt.Sprintf(" %d/%d ", cur+1, len(rows))
	case stateHelp:
		return []footerHint{{"esc", "back"}, {"q", "quit"}}, ""
	case stateSettings:
		if m.confirmOverwrite {
			return []footerHint{{"y", "overwrite"}, {"n/esc", "cancel"}, {"q", "quit"}}, " overwrite "
		}
		if m.editing {
			return []footerHint{{"enter", "save"}, {"esc", "cancel"}, {"←/→", "cursor"}, {"ctrl+c", "quit"}}, pos
		}
		return []footerHint{{"↑/↓", "move"}, {"←/→", "change"}, {"enter", "edit/start"}, {"esc", "home"}, {"q", "quit"}}, pos
	case stateCut:
		cutPos := fmt.Sprintf(" %d/%d ", m.cutFocus+1, cutRowCount)
		if m.confirmOverwrite {
			return []footerHint{{"y", "overwrite"}, {"n/esc", "cancel"}, {"q", "quit"}}, " overwrite "
		}
		if m.cutEditing {
			return []footerHint{{"enter", "save"}, {"esc", "cancel"}, {"←/→", "cursor"}, {"ctrl+c", "quit"}}, cutPos
		}
		return []footerHint{{"↑/↓", "move"}, {"enter", "edit/start"}, {"esc", "home"}, {"q", "quit"}}, cutPos
	case stateEncoding:
		if m.job == jobCut {
			return []footerHint{{"c", "cancel"}, {"ctrl+c", "cancel & quit"}}, " cut "
		}
		return []footerHint{{"c", "cancel"}, {"ctrl+c", "cancel & quit"}}, fmt.Sprintf(" pass %d/%d ", m.encodingPass, m.encodingPasses)
	case stateCanceling:
		return []footerHint{{"", "waiting for ffmpeg to stop…"}}, " stopping "
	case stateComplete:
		if m.job == jobCut {
			return []footerHint{{"r", "edit cut"}, {"q", "quit"}, {"esc", "home"}}, " 100% "
		}
		return []footerHint{{"r", "settings"}, {"q", "quit"}, {"esc", "home"}}, " 100% "
	case stateFailed:
		if m.job == jobCut {
			return []footerHint{{"r", "edit cut"}, {"q", "quit"}, {"esc", "home"}}, ""
		}
		return []footerHint{{"r", "settings"}, {"q", "quit"}, {"esc", "home"}}, ""
	default:
		return nil, ""
	}
}

// ---------- rendering: shared blocks ----------

// renderPanel draws a titled, rounded floating window with exact block width.
// activeLine gets the focused-row background highlight; pass -1 for none.
func (m *model) renderPanel(title string, titleColor, borderColor color.Color, rows []string, activeLine int) []string {
	bw := m.blockWidth()
	iw := m.innerWidth()

	border := lipgloss.NewStyle().Foreground(borderColor).Background(m.pal().base)
	titleStyle := lipgloss.NewStyle().Foreground(titleColor).Background(m.pal().base).Bold(true)
	titleW := ansi.StringWidth(title)
	fill := bw - titleW - 5
	if fill < 0 {
		fill = 0
	}
	top := border.Render("╭─") + titleStyle.Render(" "+title+" ") + border.Render(strings.Repeat("─", fill)+"╮")
	bottom := border.Render("╰" + strings.Repeat("─", maxInt(0, bw-2)) + "╯")

	out := make([]string, 0, len(rows)+2)
	out = append(out, top)
	for i, row := range rows {
		bg := color.Color(m.pal().base)
		if i == activeLine {
			bg = m.pal().rowBg
		}
		if ansi.StringWidth(row) != iw {
			row = fitANSI(row, iw, bg)
		}
		out = append(out, border.Render("│")+row+border.Render("│"))
	}
	out = append(out, bottom)
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ---------- rendering: home, defaults and help ----------

// homeItems is the home menu. Each item carries the plain-symbol icon and
// accent color of the screen it opens, so the menu shows the color coding
// used across the app.
var homeItems = []struct {
	style iconStyle
	label string
	desc  string
}{
	{styleEncode, "Encode a video", "pick a video file and encode it"},
	{styleCut, "Cut a video", "cut out a clip, no re-encode"},
	{styleSettings, "Settings", "themes, icons and video defaults"},
	{styleHelp, "Help", "keys and quick guide"},
	{styleQuit, "Quit", "close T-encode"},
}

func (m *model) homeHeader(withLogo bool) []string {
	bw := m.blockWidth()
	var lines []string
	if withLogo {
		lines = append(lines, m.logoLines(bw)...)
		lines = append(lines, fitANSI("", bw, m.pal().base))
	} else {
		lines = append(lines, centerANSI(st("T-encode", m.pal().bright, m.pal().base, true), bw, m.pal().base))
	}
	lines = append(lines, centerANSI(st("terminal video encoder", m.pal().muted, m.pal().base, false), bw, m.pal().base))
	return lines
}

func (m *model) homePanel() []string {
	iw := m.innerWidth()
	rows := make([]string, 0, len(homeItems))
	for i, item := range homeItems {
		active := i == m.homeCursor
		bg := color.Color(m.pal().base)
		if active {
			bg = m.pal().rowBg
		}
		fg := color.Color(m.pal().text)
		if active {
			fg = m.pal().bright
		}
		row := m.focusPrefix(active, bg) +
			st(m.iconText(item.style), m.pal().accent(item.style.accent), bg, active && !m.useIconFont()) +
			bgSpaces(1, bg) +
			st(fmt.Sprintf("%-18s", item.label), fg, bg, active) +
			bgSpaces(2, bg) +
			st(item.desc, m.pal().muted, bg, false)
		rows = append(rows, fitANSI(row, iw, bg))
	}
	return m.renderPanel("Menu", m.accent(), m.pal().border, rows, m.homeCursor)
}

func (m *model) renderHomeView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.homePanel()
	fixed := 2 + 1 + len(panel) // header without wordmark, blank row, panel
	withLogo := m.useLogo(fixed, bodyRows)
	lines := m.homeHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	return lines
}

// cycleDefaults changes the selected setting on the Settings page.
func (m *model) cycleDefaults(delta int) {
	d := &m.defaults
	switch m.defaultsFocus {
	case defFormat:
		d.format = m.cycleOption(formatOptions, d.format, delta)
		if !m.encoderAvailable(d.format, d.encoder) {
			d.encoder = m.preferredEncoder(d.format)
		}
	case defEncoder:
		opts := m.catalog.EncodersForFormat(d.format)
		if len(opts) == 0 {
			return
		}
		names := make([]string, len(opts))
		for i, opt := range opts {
			names[i] = opt.Name
		}
		d.encoder = m.cycleOption(names, d.encoder, delta)
	case defScale:
		d.scale = m.cycleOption(scaleOptions, d.scale, delta)
	case defAudio:
		d.audioBitrate = m.cycleOption(audioBitrateOptions, d.audioBitrate, delta)
	case defTwoPass:
		d.twoPass = !d.twoPass
	case defPreset:
		m.cyclePreset(delta)
		return
	case defTheme:
		m.setTheme(m.theme + delta)
		m.saveSettings(changeTheme)
		return
	case defIcons:
		if m.icons == iconModeFont {
			m.icons = iconModePlain
		} else {
			m.icons = iconModeFont
		}
		m.saveSettings(changeIcons)
		return
	default:
		return
	}
	// Any change to a video default makes the settings custom and saves them
	// for the next start.
	m.activePreset = ""
	m.saveSettings(changeVideoDefaults)
}

func (m *model) defaultRow(row int) string {
	active := m.defaultsFocus == row
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(m.pal().text)
	if active {
		labelStyle = labelStyle.Foreground(m.pal().bright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, defaultLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.defaultValue(row, vw, active), vw, bg)
	return m.focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) defaultValue(row, vw int, active bool) string {
	d := m.defaults
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	switch row {
	case defFormat:
		return m.cycleValue(d.format, m.accent(), vw, active, true)
	case defEncoder:
		for _, opt := range m.catalog.EncodersForFormat(d.format) {
			if opt.Name == d.encoder {
				return m.cycleValue(opt.Label, m.accent(), vw, active, false)
			}
		}
		return st(ansi.Truncate("no encoder for ."+d.format+" in this FFmpeg build", vw, "…"), m.pal().red, bg, false)
	case defScale:
		return m.cycleValue(d.scale, m.pal().bright, vw, active, false)
	case defAudio:
		return m.cycleValue(d.audioBitrate, m.pal().bright, vw, active, false)
	case defTwoPass:
		state, fg := "off", color.Color(m.pal().muted)
		if d.twoPass {
			state, fg = "on", m.pal().green
		}
		return m.cycleValue(state, fg, vw, active, d.twoPass)
	case defPreset:
		label, fg, bold := presetCustomLabel, color.Color(m.pal().bright), false
		if m.activePreset != "" {
			label, fg, bold = m.activePreset, m.accent(), true
		}
		return m.cycleValue(label, fg, vw, active, bold)
	case defTheme:
		return m.cycleValue(themes[m.theme].name, m.accent(), vw, active, true)
	case defIcons:
		label, fg, bold := "Plain symbols", color.Color(m.pal().bright), false
		if m.icons == iconModeFont {
			label, fg, bold = "Icon font", m.accent(), true
		}
		return m.cycleValue(label, fg, vw, active, bold)
	}
	return ""
}

// defaultGroup is one labeled group on the Settings page. Its rows are
// [from, to); notes returns the note lines shown under the group's panel.
type defaultGroup struct {
	title string
	from  int
	to    int
	notes func(m *model, bw int) [][]string
}

// defaultGroups lists the Settings groups in focus order. Rows defFormat to
// defPreset are the video defaults and the preset picker; defTheme and
// defIcons are the appearance settings.
var defaultGroups = []defaultGroup{
	{"Encoding", defFormat, defTheme, (*model).encodingNotes},
	{"Appearance", defTheme, defRowCount, (*model).appearanceNotes},
}

// encodingNotes is the note under the Encoding group.
func (m *model) encodingNotes(bw int) [][]string {
	text := "These video defaults are used for the next video you open."
	if m.activePreset != "" {
		text = fmt.Sprintf("Preset %q is used for the next video you open.", m.activePreset)
	}
	note := m.centeredNote("• ", m.accent(), text, m.pal().muted, bw)
	return [][]string{note}
}

// appearanceNotes is the note under the Appearance group. It warns when the
// settings file cannot be read or written, or when Icon font is picked but
// the font is not installed. Both problems share one note so the page keeps
// its height at 64x20.
func (m *model) appearanceNotes(bw int) [][]string {
	fontMissing := m.useIconFont() && !iconFontAvailable()
	if m.settingsNote != "" {
		text := m.settingsNote
		if fontMissing {
			text += " " + settingsFontNote
		}
		warn := m.centeredNote("! ", m.pal().yellow, text, m.pal().text, bw)
		return [][]string{warn}
	}
	if fontMissing {
		warn := m.centeredNote("! ", m.pal().yellow, "Icon font is not installed. Install T-encode Icons, or pick Plain symbols.", m.pal().text, bw)
		return [][]string{warn}
	}
	note := m.centeredNote("• ", m.accent(), "Icon font uses the T-encode Icons font. Plain symbols work in any terminal.", m.pal().muted, bw)
	return [][]string{note}
}

// defaultsPanel renders one Settings group. The focused group keeps the accent
// color on its title; the other group titles stay muted.
func (m *model) defaultsPanel(g defaultGroup) []string {
	active := -1
	if m.defaultsFocus >= g.from && m.defaultsFocus < g.to {
		active = m.defaultsFocus - g.from
	}
	rows := make([]string, 0, g.to-g.from)
	for row := g.from; row < g.to; row++ {
		rows = append(rows, m.defaultRow(row))
	}
	titleColor := color.Color(m.pal().muted)
	if active >= 0 {
		titleColor = m.accent()
	}
	return m.renderPanel(g.title, titleColor, m.pal().border, rows, active)
}

func (m *model) renderDefaultsView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panels := make([][]string, len(defaultGroups))
	noteLines := 0
	fixed := 2 + 1 // compact header and blank row
	for i, g := range defaultGroups {
		panels[i] = m.defaultsPanel(g)
		if i > 0 {
			fixed++ // blank row between groups
		}
		fixed += len(panels[i])
		for _, note := range g.notes(m, bw) {
			noteLines += len(note)
		}
	}
	withLogo := m.useLogo(fixed+noteLines, bodyRows)
	budget := bodyRows - fixed
	if withLogo {
		budget -= logoHeight
	}
	// When the notes do not all fit, the Appearance note has priority: it
	// carries warnings that must stay readable at 64x20. The Encoding note
	// only gets the rows left over, so it never cuts a warning short.
	appNote := defaultGroups[len(defaultGroups)-1].notes(m, bw)
	appLines := 0
	for _, note := range appNote {
		appLines += len(note)
	}
	encBudget := budget
	if budget < noteLines {
		encBudget = budget - appLines
		if encBudget < 0 {
			encBudget = 0
		}
	}
	lines := m.pageHeader(withLogo, "Settings", "video defaults, themes and icons")
	lines = append(lines, fitANSI("", bw, m.pal().base))
	for i, g := range defaultGroups {
		if i > 0 {
			lines = append(lines, fitANSI("", bw, m.pal().base))
		}
		lines = append(lines, panels[i]...)
		groupBudget := budget
		if i == 0 {
			groupBudget = encBudget
		}
		if groupBudget > 0 {
			notes := fitNoteGroups(groupBudget, bw, g.notes(m, bw)...)
			lines = append(lines, notes...)
			budget -= len(notes)
		}
	}
	return lines
}

var helpTopics = []struct{ label, text string }{
	{"Encode", "Home → Encode a video, or: T-encode FILE"},
	{"Cut", "Home → Cut a video: trim a clip, no re-encode"},
	{"Home", "↑/↓ move · Enter open · q quit"},
	{"Settings", "Encoding, Preset, Theme, Icons"},
	{"Select", "↑/↓ move · ← parent · Enter or → open"},
	{"Path", "/ opens a path field in the picker"},
	{"Options", "↑/↓ move · ←/→ change · Enter edit/start"},
	{"Goal Size", "blank = CRF quality · MB = target size"},
	{"2-Pass", "Goal Size + libx264 or libx265 only"},
	{"Output", "<name>_tencoded.<format> beside the video"},
	{"Cancel", "c cancels · Ctrl+C cancels and quits"},
	{"Back", "Esc returns to the menu or home"},
	{"Quit", "q or Ctrl+C"},
}

func (m *model) helpPanel() []string {
	iw := m.innerWidth()
	rows := make([]string, 0, len(helpTopics))
	for _, topic := range helpTopics {
		row := st("  "+fmt.Sprintf("%-9s ", topic.label), m.pal().cyan, m.pal().base, false) +
			st(topic.text, m.pal().text, m.pal().base, false)
		rows = append(rows, fitANSI(row, iw, m.pal().base))
	}
	return m.renderPanel("Help", m.accent(), m.pal().border, rows, -1)
}

func (m *model) renderHelpView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.helpPanel()
	fixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(fixed, bodyRows)
	lines := m.pageHeader(withLogo, "Help", "keys and quick guide")
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	return lines
}

// ---------- rendering: settings ----------

// renderFormView lays out a settings-style screen: dashboard header, one
// panel, and notes under it. Compact header (2 rows) + blank row + float +
// notes. The wordmark only shows when all of that still fits, so notes are
// never pushed off-screen.
func (m *model) renderFormView(panel []string, groups [][]string) []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	totalNotes := 0
	for _, g := range groups {
		totalNotes += len(g)
	}
	compactFixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(compactFixed+totalNotes, bodyRows)
	notesBudget := bodyRows - compactFixed
	if withLogo {
		notesBudget -= logoHeight
	}
	notes := fitNoteGroups(notesBudget, bw, groups...)

	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	lines = append(lines, notes...)
	return lines
}

func (m *model) renderSettingsView() []string {
	return m.renderFormView(m.settingsPanel(), m.settingsNoteGroups())
}

// ---------- rendering: cut ----------

func (m *model) renderCutView() []string {
	return m.renderFormView(m.cutPanel(), m.cutNoteGroups())
}

func (m *model) cutPanel() []string {
	rows := make([]string, 0, cutRowCount)
	for row := 0; row < cutRowCount; row++ {
		if row == cutRowGo {
			rows = append(rows, m.startCutRow())
			continue
		}
		rows = append(rows, m.cutRow(row))
	}
	return m.renderPanel("Cut", m.accent(), m.pal().border, rows, m.cutFocus)
}

func (m *model) startCutRow() string {
	active := m.cutFocus == cutRowGo
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	line := m.focusPrefix(active, bg) + st("▸ Start Cut", m.accent(), bg, true)
	if active {
		line += st("   press enter to cut", m.pal().muted, bg, false)
	}
	return fitANSI(line, m.innerWidth(), bg)
}

func (m *model) cutRow(row int) string {
	active := m.cutFocus == row
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(m.pal().text)
	if active {
		labelStyle = labelStyle.Foreground(m.pal().bright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, cutLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.cutValue(row, vw, active), vw, bg)
	return m.focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) cutValue(row, vw int, active bool) string {
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	if row == cutRowOutput {
		if m.cutEditing && m.cutEditRow == cutRowOutput {
			return fitANSI(m.cutOutputInput.View(), vw, bg)
		}
		txt := ellipsizeMiddle(m.cutOutputInput.Value(), vw)
		if active {
			return st(txt, m.pal().bright, bg, true)
		}
		return st(txt, m.pal().text, bg, false)
	}

	bracketFg := color.Color(m.pal().muted)
	bracketBold := false
	if active {
		bracketFg = m.accent()
		bracketBold = true
	}
	ti := &m.cutStartInput
	placeholder := "blank = " + formatCutClock(0)
	if row == cutRowEnd {
		ti = &m.cutEndInput
		placeholder = "blank = " + formatCutClock(m.media.Duration)
	}
	if m.cutEditing && m.cutEditRow == row {
		return st("[ ", bracketFg, bg, bracketBold) + ti.View() + st(" ]", bracketFg, bg, bracketBold)
	}
	val := strings.TrimSpace(ti.Value())
	inner, fg, bold := val, color.Color(m.pal().bright), true
	if inner == "" {
		inner, fg, bold = placeholder, m.pal().muted, false
	}
	// Brackets hug the value when idle; editing keeps a fixed field width.
	field := st(ansi.Truncate(inner, maxInt(1, vw-6), "…"), fg, bg, bold)
	return st("[ ", bracketFg, bg, bracketBold) + field + st(" ]", bracketFg, bg, bracketBold)
}

// cutNoteGroups returns the notes under the cut panel in display order:
// fast-cut hint, cut range (or live validation error or tip), status. Status
// has the highest priority when space is tight, then the range, then the hint.
func (m *model) cutNoteGroups() [][]string {
	bw := m.blockWidth()
	var hint, rangeNote, status []string

	rawStart := strings.TrimSpace(m.cutStartInput.Value())
	rawEnd := strings.TrimSpace(m.cutEndInput.Value())
	start, end, rerr := parseCutRange(rawStart, rawEnd, m.media.Duration)
	switch {
	case rerr != nil:
		rangeNote = m.centeredNote("! ", m.pal().red, rerr.Error(), m.pal().text, bw)
	case rawStart == "" && rawEnd == "":
		rangeNote = m.centeredNote("• ", m.accent(), "Set Start or End, or both. Leave one blank to cut from the start or to the end.", m.pal().muted, bw)
	default:
		rangeNote = m.centeredNote("CUT  ", m.accent(),
			fmt.Sprintf("%s → %s · %s clip · no re-encode", formatCutClock(start), formatCutClock(end), formatClipLength(end-start)),
			m.pal().muted, bw)
	}
	hint = m.centeredNote("• ", m.accent(), "Fast cut: no re-encode, starts at the nearest keyframe before Start; the file can be longer than requested.", m.pal().muted, bw)

	// Avoid printing the same validation error twice (live input error + status).
	if !(m.status.kind == statusError && rerr != nil && m.status.text == rerr.Error()) {
		switch m.status.kind {
		case statusError:
			status = m.centeredNote("! ", m.pal().red, m.status.text, m.pal().text, bw)
		case statusNotice:
			status = m.centeredNote("! ", m.pal().yellow, m.status.text, m.pal().text, bw)
		case statusInfo:
			status = m.centeredNote("• ", m.accent(), m.status.text, m.pal().text, bw)
		}
	}
	return [][]string{hint, rangeNote, status}
}

func (m *model) settingsPanel() []string {
	rows := make([]string, 0, rowCount)
	for row := 0; row < rowCount; row++ {
		if row == rowStart {
			rows = append(rows, m.startRow())
			continue
		}
		rows = append(rows, m.settingRow(row))
	}
	return m.renderPanel("Settings", m.accent(), m.pal().border, rows, m.focus)
}

// focusPrefix marks the focused list row with a small bar in the screen
// accent color.
func (m *model) focusPrefix(active bool, bg color.Color) string {
	if active {
		return st("▌ ", m.accent(), bg, true)
	}
	return bgSpaces(focusPrefixWidth, bg)
}

func (m *model) settingRow(row int) string {
	active := m.focus == row
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(m.pal().text)
	if active {
		labelStyle = labelStyle.Foreground(m.pal().bright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, settingLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.settingValue(row, vw, active), vw, bg)
	return m.focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) startRow() string {
	active := m.focus == rowStart
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	line := m.focusPrefix(active, bg) + st("▸ Start Encode", m.accent(), bg, true)
	if active {
		line += st("   press enter to encode", m.pal().muted, bg, false)
	}
	return fitANSI(line, m.innerWidth(), bg)
}

func (m *model) cycleValue(text string, fg color.Color, width int, active, bold bool) string {
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	arrow := color.Color(m.pal().muted)
	if active {
		arrow = m.accent()
	}
	innerMax := width - 4
	if innerMax < 1 {
		innerMax = 1
	}
	if ansi.StringWidth(text) > innerMax {
		text = ansi.Truncate(text, innerMax, "…")
	}
	return st("‹ ", arrow, bg, false) + st(text, fg, bg, bold) + st(" ›", arrow, bg, false)
}

func (m *model) settingValue(row, vw int, active bool) string {
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}

	switch row {
	case rowFormat:
		return m.cycleValue(m.format, m.accent(), vw, active, true)

	case rowEncoder:
		opts := m.catalog.EncodersForFormat(m.format)
		if len(opts) == 0 {
			return st(ansi.Truncate("no encoder for ."+m.format+" in this FFmpeg build", vw, "…"), m.pal().red, bg, false)
		}
		label := ""
		for _, opt := range opts {
			if opt.Name == m.encoder {
				label = opt.Label
				break
			}
		}
		if label == "" {
			label = "select an encoder"
		}
		return m.cycleValue(label, m.accent(), vw, active, false)

	case rowGoal:
		return m.goalValue(vw, active)

	case rowScale:
		return m.cycleValue(m.scale, m.pal().bright, vw, active, false)

	case rowAudio:
		val := m.cycleValue(m.audioBitrate, m.pal().bright, vw, active, false)
		if !m.media.HasAudio {
			val += st("  no audio track", m.pal().muted, bg, false)
		}
		return val

	case rowTwoPass:
		state := "off"
		fg := color.Color(m.pal().muted)
		if m.twoPass {
			state, fg = "on", m.pal().green
		}
		val := m.cycleValue(state, fg, vw, active, m.twoPass)
		if !m.twoPassApplicable() {
			val += st("  inactive · needs Goal + libx264/x265", m.pal().muted, bg, false)
		}
		return val

	case rowOutput:
		if m.editing && m.editRow == rowOutput {
			return fitANSI(m.outputInput.View(), vw, bg)
		}
		path := m.outputInput.Value()
		txt := ellipsizeMiddle(path, vw)
		if active {
			return st(txt, m.pal().bright, bg, true)
		}
		return st(txt, m.pal().text, bg, false)
	}
	return ""
}

func (m *model) goalValue(vw int, active bool) string {
	bg := color.Color(m.pal().base)
	if active {
		bg = m.pal().rowBg
	}
	bracketFg := color.Color(m.pal().muted)
	bracketBold := false
	if active {
		bracketFg = m.accent()
		bracketBold = true
	}
	if m.editing && m.editRow == rowGoal {
		val := strings.TrimSpace(m.goalInput.Value())
		out := st("[ ", bracketFg, bg, bracketBold) + m.goalInput.View() + st(" ]", bracketFg, bg, bracketBold)
		if val != "" {
			out += st(" MB", m.pal().muted, bg, false)
		}
		return out
	}
	val := strings.TrimSpace(m.goalInput.Value())
	inner := val
	fg := color.Color(m.pal().bright)
	bold := true
	if inner == "" {
		inner = "blank = CRF"
		fg = m.pal().muted
		bold = false
	}
	// Brackets hug the value when idle; editing keeps a fixed field width.
	field := st(ansi.Truncate(inner, maxInt(1, vw-6), "…"), fg, bg, bold)
	out := st("[ ", bracketFg, bg, bracketBold) + field + st(" ]", bracketFg, bg, bracketBold)
	if val != "" {
		out += st(" MB", m.pal().muted, bg, false)
	}
	return out
}

// settingsNoteGroups returns the notes under the settings float in display
// order: plan (or validation error), warning, status. When space is tight the
// status is kept first, then the warning, then the plan.
func (m *model) settingsNoteGroups() [][]string {
	bw := m.blockWidth()
	var planOrErr, warning, status []string

	goal, gerr := parseGoalValue(m.goalInput.Value())
	if gerr != nil {
		planOrErr = m.centeredNote("! ", m.pal().red, gerr.Error(), m.pal().text, bw)
	} else {
		plan, err := MakePlan(m.previewConfig(goal), m.catalog.Available)
		if err != nil {
			planOrErr = m.centeredNote("! ", m.pal().red, err.Error(), m.pal().text, bw)
		} else {
			planOrErr = m.centeredNote("PLAN  ", m.accent(), planSummaryText(plan), m.pal().muted, bw)
			if plan.Bitrate.Warning != "" {
				warning = m.centeredNote("! ", m.pal().yellow, plan.Bitrate.Warning, m.pal().text, bw)
			}
		}
	}

	// Avoid printing the same validation error twice (live input error + status).
	if !(m.status.kind == statusError && gerr != nil && m.status.text == gerr.Error()) {
		switch m.status.kind {
		case statusError:
			status = m.centeredNote("! ", m.pal().red, m.status.text, m.pal().text, bw)
		case statusNotice:
			status = m.centeredNote("! ", m.pal().yellow, m.status.text, m.pal().text, bw)
		case statusInfo:
			status = m.centeredNote("• ", m.accent(), m.status.text, m.pal().text, bw)
		}
	}
	return [][]string{planOrErr, warning, status}
}

func planSummaryText(plan EncodePlan) string {
	cfg := plan.Config
	audio := "no audio"
	if cfg.HasAudio {
		if cfg.AudioBitrate == "mute" {
			audio = "audio muted"
		} else {
			audio = "audio " + cfg.AudioBitrate
		}
	}
	if cfg.GoalMB > 0 {
		parts := []string{fmt.Sprintf("video %d kbps", plan.Bitrate.VideoKbps), audio}
		if plan.UseTwoPass {
			parts = append(parts, "2-pass")
		}
		parts = append(parts, fmt.Sprintf("%.0f%% safety margin", (1-goalSafetyMargin)*100))
		return strings.Join(parts, " · ")
	}
	return qualityModeLabel(cfg.Encoder) + " quality · " + cfg.Encoder + " · " + audio
}

// pendingOutputPath is the output file the overwrite question refers to.
func (m *model) pendingOutputPath() string {
	if m.pendingCut != nil {
		return m.pendingCut.Config.OutputPath
	}
	return m.pendingPlan.Config.OutputPath
}

// renderConfirmView shows the overwrite question as a centered panel.
func (m *model) renderConfirmView() []string {
	bw := m.blockWidth()
	iw := m.innerWidth()
	path := ellipsizeMiddle(m.pendingOutputPath(), maxInt(8, iw-4))
	rows := []string{
		fitANSI(st("  "+path, m.pal().bright, m.pal().base, true), iw, m.pal().base),
		fitANSI("", iw, m.pal().base),
		fitANSI(st("  This file already exists. Overwrite it?", m.pal().text, m.pal().base, false), iw, m.pal().base),
		fitANSI(st("  Press y to overwrite, or n / esc to keep it.", m.pal().muted, m.pal().base, false), iw, m.pal().base),
	}
	panel := m.renderPanel("Overwrite existing file?", m.pal().yellow, m.pal().yellow, rows, -1)
	withLogo := m.useLogo(2+1+len(panel), m.editorBodyRows())
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	return lines
}

// ---------- rendering: encoding ----------

func (m *model) renderEncodingView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.encodingPanel()
	var warning []string
	if m.job == jobEncode && m.plan.Bitrate.Warning != "" {
		warning = m.centeredNote("! ", m.pal().yellow, m.plan.Bitrate.Warning, m.pal().text, bw)
	}

	compactFixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(compactFixed+len(warning), bodyRows)
	notesBudget := bodyRows - compactFixed
	if withLogo {
		notesBudget -= logoHeight
	}
	warning = fitNoteGroups(notesBudget, bw, warning)

	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	lines = append(lines, warning...)
	return lines
}

func (m *model) encodingPanel() []string {
	if m.job == jobCut {
		return m.cutProgressPanel()
	}
	return m.encodeProgressPanel()
}

func (m *model) encodeProgressPanel() []string {
	iw := m.innerWidth()
	cfg := m.plan.Config
	rows := make([]string, 0, 8)

	// Source and output file names.
	avail := iw - 2 - 5
	if avail < 8 {
		avail = 8
	}
	srcMax := avail / 2
	dstMax := avail - srcMax
	row := "  " +
		st(ellipsizeMiddle(filepath.Base(cfg.InputPath), srcMax), m.pal().text, m.pal().base, false) +
		st("  →  ", m.accent(), m.pal().base, false) +
		st(ellipsizeMiddle(filepath.Base(cfg.OutputPath), dstMax), m.pal().bright, m.pal().base, true)
	rows = append(rows, fitANSI(row, iw, m.pal().base))

	// Settings summary.
	rows = append(rows, fitANSI(st("  "+encodingSummary(m.plan), m.pal().muted, m.pal().base, false), iw, m.pal().base))
	rows = append(rows, fitANSI("", iw, m.pal().base))

	// Pass heading with canceling indicator.
	passText := "  Encoding video"
	if m.encodingPasses > 1 {
		passText = fmt.Sprintf("  Pass %d of %d", m.encodingPass, m.encodingPasses)
	}
	left := st(passText, m.accent(), m.pal().base, true)
	right := ""
	if m.state == stateCanceling {
		right = st("stopping ffmpeg… ", m.pal().orange, m.pal().base, true)
	}
	rows = append(rows, joinSides(left, right, iw, m.pal().base))

	// Progress bar.
	bar := m.progressBar()
	rows = append(rows, fitANSI(" "+bar+" ", iw, m.pal().base))
	rows = append(rows, fitANSI("", iw, m.pal().base))

	// Live statistics, centered.
	rows = append(rows, m.progressStatsRow())

	// Output path.
	outPath := ellipsizeMiddle(cfg.OutputPath, maxInt(8, iw-12))
	rows = append(rows, fitANSI(st("  Output  ", m.pal().muted, m.pal().base, false)+st(outPath, m.pal().text, m.pal().base, false), iw, m.pal().base))

	return m.renderPanel("Encoding", m.accent(), m.pal().border, rows, -1)
}

// progressBar draws the progress bar and percentage in the current screen
// accent color.
func (m *model) progressBar() string {
	acc := m.accent()
	m.progress.EmptyColor = m.pal().border
	m.progress.FullColor = acc
	m.progress.PercentageStyle = lipgloss.NewStyle().Foreground(acc).Background(m.pal().base).Bold(true)
	return m.progress.ViewAs(m.percent)
}

// progressStatsRow shows speed, elapsed time and ETA, shared by encode and
// cut progress views.
func (m *model) progressStatsRow() string {
	speed := "--"
	if m.speed > 0 {
		speed = fmt.Sprintf("%.1fx", m.speed)
	}
	eta := "--:--:--"
	if m.hasETA {
		eta = formatClock(m.eta.Seconds())
	}
	stats := st("Speed ", m.pal().muted, m.pal().base, false) + st(speed, m.accent(), m.pal().base, true) +
		st("    Elapsed ", m.pal().muted, m.pal().base, false) + st(formatClock(m.elapsed.Seconds()), m.pal().bright, m.pal().base, true) +
		st("    ETA ", m.pal().muted, m.pal().base, false) + st(eta, m.pal().bright, m.pal().base, true)
	return centerANSI(stats, m.innerWidth(), m.pal().base)
}

func (m *model) cutProgressPanel() []string {
	iw := m.innerWidth()
	cfg := m.cutPlan.Config
	rows := make([]string, 0, 8)

	// Source and output file names.
	avail := iw - 2 - 5
	if avail < 8 {
		avail = 8
	}
	srcMax := avail / 2
	dstMax := avail - srcMax
	row := "  " +
		st(ellipsizeMiddle(filepath.Base(cfg.InputPath), srcMax), m.pal().text, m.pal().base, false) +
		st("  →  ", m.accent(), m.pal().base, false) +
		st(ellipsizeMiddle(filepath.Base(cfg.OutputPath), dstMax), m.pal().bright, m.pal().base, true)
	rows = append(rows, fitANSI(row, iw, m.pal().base))

	// Cut summary: range, clip length, and the fact that streams are copied.
	summary := fmt.Sprintf("%s → %s · %s clip · no re-encode",
		formatCutClock(cfg.Start), formatCutClock(cfg.End), formatClipLength(cfg.ClipLength))
	rows = append(rows, fitANSI(st("  "+summary, m.pal().muted, m.pal().base, false), iw, m.pal().base))
	rows = append(rows, fitANSI("", iw, m.pal().base))

	// Heading with canceling indicator.
	left := st("  Cutting video", m.accent(), m.pal().base, true)
	right := ""
	if m.state == stateCanceling {
		right = st("stopping ffmpeg… ", m.pal().orange, m.pal().base, true)
	}
	rows = append(rows, joinSides(left, right, iw, m.pal().base))

	// Progress bar.
	bar := m.progressBar()
	rows = append(rows, fitANSI(" "+bar+" ", iw, m.pal().base))
	rows = append(rows, fitANSI("", iw, m.pal().base))

	// Live statistics, centered.
	rows = append(rows, m.progressStatsRow())

	// Output path.
	outPath := ellipsizeMiddle(cfg.OutputPath, maxInt(8, iw-12))
	rows = append(rows, fitANSI(st("  Output  ", m.pal().muted, m.pal().base, false)+st(outPath, m.pal().text, m.pal().base, false), iw, m.pal().base))

	return m.renderPanel("Cutting", m.accent(), m.pal().border, rows, -1)
}

func encodingSummary(plan EncodePlan) string {
	cfg := plan.Config
	parts := []string{cfg.Encoder, cfg.Format, "scale " + cfg.Scale}
	if !cfg.HasAudio {
		parts = append(parts, "no audio")
	} else if cfg.AudioBitrate == "mute" {
		parts = append(parts, "audio muted")
	} else {
		parts = append(parts, "audio "+cfg.AudioBitrate)
	}
	if plan.UseTwoPass {
		parts = append(parts, "2-pass")
	} else if cfg.GoalMB > 0 {
		parts = append(parts, fmt.Sprintf("goal %.2f MB", cfg.GoalMB))
	} else {
		parts = append(parts, strings.ToLower(qualityModeLabel(cfg.Encoder)))
	}
	return strings.Join(parts, " · ")
}

// ---------- rendering: completion and failure ----------

func (m *model) renderCompleteView() []string {
	bw := m.blockWidth()
	iw := m.innerWidth()
	res := m.result
	cut := m.job == jobCut
	cfg := m.plan.Config
	rows := make([]string, 0, 9)

	doneLabel := "Encoding finished"
	if cut {
		doneLabel = "Cut finished"
	}
	row0 := st("  "+iconDone+" ", m.pal().green, m.pal().base, true) +
		st(doneLabel, m.pal().bright, m.pal().base, true) +
		st("  ·  "+formatClock(res.Elapsed.Seconds())+" elapsed", m.pal().muted, m.pal().base, false)
	rows = append(rows, fitANSI(row0, iw, m.pal().base))
	rows = append(rows, fitANSI("", iw, m.pal().base))

	labelW := 13
	valW := iw - labelW - 3
	if valW < 8 {
		valW = 8
	}
	addRow := func(label, value string, fg color.Color, bold bool) {
		lbl := st(fmt.Sprintf("  %-*s", labelW, label), m.pal().muted, m.pal().base, false)
		val := st(ellipsizeMiddle(value, valW), fg, m.pal().base, bold)
		rows = append(rows, fitANSI(lbl+" "+fitANSI(val, valW, m.pal().base), iw, m.pal().base))
	}
	// Long output paths wrap onto extra lines so the full path stays visible.
	addPathRow := func(label, value string) {
		chunks := wrapPlain(value, valW)
		if len(chunks) > 4 {
			chunks = wrapPlain(ellipsizeMiddle(value, valW*4-1), valW)
			if len(chunks) > 4 {
				chunks = chunks[:4]
				chunks[3] = ellipsizeMiddle(chunks[3], valW)
			}
		}
		if len(chunks) == 0 {
			chunks = []string{""}
		}
		indent := strings.Repeat(" ", 2+labelW+1)
		for i, chunk := range chunks {
			if i == 0 {
				lbl := st(fmt.Sprintf("  %-*s", labelW, label), m.pal().muted, m.pal().base, false)
				val := fitANSI(st(chunk, m.pal().bright, m.pal().base, false), valW, m.pal().base)
				rows = append(rows, fitANSI(lbl+" "+val, iw, m.pal().base))
			} else {
				rows = append(rows, fitANSI(st(indent+chunk, m.pal().bright, m.pal().base, false), iw, m.pal().base))
			}
		}
	}

	addPathRow("Output path", res.OutputPath)
	addRow("Final size", formatBytes(res.OutputSize), m.pal().green, true)

	if cut {
		cc := m.cutPlan.Config
		addRow("Clip", fmt.Sprintf("%s → %s · %s", formatCutClock(cc.Start), formatCutClock(cc.End), formatClipLength(cc.ClipLength)), m.pal().text, false)
		if res.OutputDuration > 0 {
			fileVal := formatCutClock(res.OutputDuration)
			if extra := res.OutputDuration - cc.ClipLength; extra > 0.05 {
				fileVal += fmt.Sprintf(" · +%s lead-in", formatClipLength(extra))
			}
			addRow("File length", fileVal, m.pal().text, false)
		}
	} else if cfg.GoalMB > 0 {
		targetBytes := int64(math.Round(cfg.GoalMB * bytesPerMB))
		delta := res.OutputSize - targetBytes
		switch {
		case delta > 0:
			addRow("Target size", fmt.Sprintf("%s goal · over by %s", formatBytes(targetBytes), formatBytes(delta)), m.pal().orange, true)
		case delta < 0:
			addRow("Target size", fmt.Sprintf("%s goal · under by %s", formatBytes(targetBytes), formatBytes(-delta)), m.pal().green, false)
		default:
			addRow("Target size", formatBytes(targetBytes)+" goal · on target", m.pal().green, false)
		}
	} else {
		addRow("Target size", "not set · quality (CRF) mode", m.pal().muted, false)
	}

	if m.media.SizeBytes > 0 {
		saved := (1 - float64(res.OutputSize)/float64(m.media.SizeBytes)) * 100
		if res.OutputSize <= m.media.SizeBytes {
			fg := color.Color(m.pal().green)
			if saved < 0.05 {
				fg = m.pal().muted
			}
			addRow("Saved", fmt.Sprintf("%.1f%% vs original (%s → %s)", saved, formatBytes(m.media.SizeBytes), formatBytes(res.OutputSize)), fg, false)
		} else {
			addRow("Saved", fmt.Sprintf("%.1f%% vs original (%s larger)", saved, formatBytes(res.OutputSize-m.media.SizeBytes)), m.pal().orange, false)
		}
	} else {
		addRow("Saved", "n/a · original size unknown", m.pal().muted, false)
	}
	timeLabel := "Encode time"
	panelTitle := "Encode complete"
	if cut {
		timeLabel = "Cut time"
		panelTitle = "Cut complete"
	}
	addRow(timeLabel, formatClock(res.Elapsed.Seconds()), m.pal().text, false)

	panel := m.renderPanel(panelTitle, m.pal().green, m.pal().border, rows, -1)
	withLogo := m.useLogo(2+1+len(panel), m.editorBodyRows())
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	return lines
}

func (m *model) renderFailedView() []string {
	bw := m.blockWidth()
	iw := m.innerWidth()
	bodyRows := m.editorBodyRows()

	cut := m.job == jobCut
	errText := "Encoding failed."
	if cut {
		errText = "Cutting failed."
	}
	if m.result.Err != nil {
		errText = m.result.Err.Error()
	}
	errLines := wrapPlain(errText, maxInt(8, iw-4))

	detail := strings.TrimSpace(m.result.Detail)
	hasDetail := detail != ""
	detailLines := wrapPlain(detail, maxInt(8, iw-4))
	if len(detailLines) > 6 {
		detailLines = detailLines[len(detailLines)-6:]
	}

	note := "Any partial output file was removed. Your source file is unchanged."
	noteColor := color.Color(m.pal().muted)
	if m.result.CleanupErr != nil {
		note = fmt.Sprintf("The partial output could not be removed: %v. Your source file is unchanged.", m.result.CleanupErr)
		noteColor = m.pal().orange
	}
	noteLines := m.centeredNote("", m.pal().base, note, noteColor, bw)

	// panelRows counts the float rows for a chosen number of detail lines.
	panelRows := func(nDetail int) int {
		n := len(errLines)
		if hasDetail && nDetail > 0 {
			n += 2 + nDetail // blank row, "ffmpeg output" label, detail lines
		}
		return n
	}
	// Compact header (2) + blank row (1) + float borders (2) + note lines.
	totalRows := func(nDetail, noteCount int) int {
		return 2 + 1 + panelRows(nDetail) + 2 + noteCount
	}

	// Keep the cleanup note first, then fit as many detail lines as possible,
	// and show the wordmark only when everything still fits with it.
	nDetail := 0
	if hasDetail {
		nDetail = len(detailLines)
	}
	withLogo := m.useLogo(totalRows(nDetail, len(noteLines)), bodyRows)
	if !withLogo {
		for nDetail > 0 && totalRows(nDetail, len(noteLines)) > bodyRows {
			nDetail--
		}
	}
	keptNotes := noteLines
	if !withLogo && totalRows(0, len(noteLines)) > bodyRows {
		keptNotes = fitNoteGroups(bodyRows-totalRows(0, 0), bw, noteLines)
	}

	rows := make([]string, 0, panelRows(nDetail))
	for i, part := range errLines {
		if i == 0 {
			rows = append(rows, fitANSI(st("  "+iconFailed+" ", m.pal().red, m.pal().base, true)+st(part, m.pal().bright, m.pal().base, true), iw, m.pal().base))
		} else {
			rows = append(rows, fitANSI("    "+st(part, m.pal().bright, m.pal().base, true), iw, m.pal().base))
		}
	}
	if hasDetail && nDetail > 0 {
		rows = append(rows, fitANSI("", iw, m.pal().base))
		rows = append(rows, fitANSI(st("  ffmpeg output", m.pal().muted, m.pal().base, false), iw, m.pal().base))
		for _, part := range detailLines[len(detailLines)-nDetail:] {
			rows = append(rows, fitANSI("    "+st(part, m.pal().text, m.pal().base, false), iw, m.pal().base))
		}
	}
	panelTitle := "Encode failed"
	if cut {
		panelTitle = "Cut failed"
	}
	panel := m.renderPanel(panelTitle, m.pal().red, m.pal().border, rows, -1)
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, m.pal().base))
	lines = append(lines, panel...)
	lines = append(lines, keptNotes...)
	return lines
}
