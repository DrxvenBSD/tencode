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

// Palette: Tokyo Night, a dark colorscheme.
var (
	colBase   = lipgloss.Color("#1a1b26") // screen background
	colMantle = lipgloss.Color("#16161e") // top header and hint bar
	colRowBg  = lipgloss.Color("#292e42") // focused row and value blocks
	colBorder = lipgloss.Color("#3b4261") // float borders
	colSubtle = lipgloss.Color("#414868") // brackets
	colMuted  = lipgloss.Color("#565f89") // comments and secondary text
	colDim    = lipgloss.Color("#a9b1d6") // hint labels and wordmark
	colText   = lipgloss.Color("#c0caf5") // normal text
	colBright = lipgloss.Color("#e6ebff") // bold highlights
	colCyan   = lipgloss.Color("#7dcfff")
	colBlue   = lipgloss.Color("#7aa2f7")
	colPurple = lipgloss.Color("#bb9af7")
	colGreen  = lipgloss.Color("#9ece6a")
	colYellow = lipgloss.Color("#e0af68")
	colOrange = lipgloss.Color("#ff9e64")
	colRed    = lipgloss.Color("#f7768e")
)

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
	// defaults are used when a video is opened; defaultsFocus is the selected
	// row on the Settings page.
	defaults      encodeDefaults
	defaultsFocus int
	homeCursor    int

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

	m := &model{
		catalog:        catalog,
		width:          80,
		height:         24,
		goalInput:      goal,
		outputInput:    output,
		cutStartInput:  cutStart,
		cutEndInput:    cutEnd,
		cutOutputInput: cutOutput,
		autoOutput:     true,
		defaults: encodeDefaults{
			format:       "mp4",
			scale:        "original",
			audioBitrate: "128k",
		},
	}
	m.defaults.encoder = m.preferredEncoder(m.defaults.format)

	m.progress = progress.New(
		progress.WithColors(colCyan, colBlue, colPurple),
		progress.WithScaled(true),
	)
	m.progress.Full = '█'
	m.progress.Empty = '░'
	m.progress.EmptyColor = colBorder
	m.progress.PercentageStyle = lipgloss.NewStyle().Foreground(colBright).Background(colBase).Bold(true)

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
		return m, nil
	}
}

func (m *model) View() tea.View {
	title := "T-encode · " + m.media.FileName
	switch {
	case m.picker != nil:
		title = "T-encode · open video"
	case m.state == stateHome:
		title = "T-encode"
	case m.state == stateCut:
		title = "T-encode · cut"
	case m.state == stateDefaults:
		title = "T-encode · settings"
	case m.state == stateHelp:
		title = "T-encode · help"
	}
	v := tea.NewView(m.renderScreen())
	v.AltScreen = true
	v.WindowTitle = title
	v.BackgroundColor = colBase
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
func inputStyleState(bg, text color.Color) textinput.StyleState {
	place := lipgloss.NewStyle().Foreground(colMuted).Background(bg)
	return textinput.StyleState{
		Placeholder: place,
		Suggestion:  place,
		Prompt:      lipgloss.NewStyle().Foreground(colCyan).Background(bg),
		Text:        lipgloss.NewStyle().Foreground(text).Background(bg),
	}
}

func (m *model) configureInput(ti *textinput.Model) {
	ti.SetStyles(textinput.Styles{
		Focused: inputStyleState(colRowBg, colBright),
		Blurred: inputStyleState(colBase, colText),
		Cursor: textinput.CursorStyle{
			Color: colCyan,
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
func centeredNote(prefix string, prefixColor color.Color, text string, textColor color.Color, width int) []string {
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
			line = st(prefix, prefixColor, colBase, true) + st(part, textColor, colBase, false)
		} else {
			line = st(strings.Repeat(" ", prefixW)+part, textColor, colBase, false)
		}
		lines = append(lines, centerANSI(line, width, colBase))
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
	m.picker = newPickerState(m.startDir)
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

// logoColors is a vertical blue-to-purple gradient for the wordmark.
var logoColors = [logoRows]color.Color{
	colBlue,
	lipgloss.Color("#8aa3f6"),
	lipgloss.Color("#9da1f6"),
	lipgloss.Color("#ada0f6"),
	colPurple,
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
		centerANSI(st("Terminal too small", colYellow, colBase, true), bw, colBase),
		fitANSI("", bw, colBase),
		centerANSI(st(fmt.Sprintf("Resize to at least %d × %d", minTermWidth, minTermHeight), colMuted, colBase, false), bw, colBase),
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
	prefix := bgSpaces(left, colBase)

	var b strings.Builder
	for i := 0; i < bodyRows; i++ {
		idx := i - top
		if idx < 0 || idx >= len(content) {
			b.WriteString(bgSpaces(w, colBase))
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
			b.WriteString(bgSpaces(gap, colBase))
		}
		b.WriteString(bgSpaces(right, colBase))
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
func logoLines(bw int) []string {
	logo := buildLogo()
	lines := make([]string, 0, logoRows)
	for i, row := range logo {
		lines = append(lines, centerANSI(st(row, logoColors[i], colBase, true), bw, colBase))
	}
	return lines
}

// pageHeader returns the optional wordmark, a title, and a subtitle, centered.
func (m *model) pageHeader(withLogo bool, title, subtitle string) []string {
	bw := m.blockWidth()
	lines := make([]string, 0, logoHeight+2)
	if withLogo {
		lines = append(lines, logoLines(bw)...)
		lines = append(lines, fitANSI("", bw, colBase))
	}
	if title != "" {
		lines = append(lines, centerANSI(st(ellipsizeMiddle(title, bw), colBright, colBase, true), bw, colBase))
	}
	if subtitle != "" {
		lines = append(lines, centerANSI(st(ellipsizeMiddle(subtitle, bw), colMuted, colBase, false), bw, colBase))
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
	bg := colMantle
	badge, badgeColor := m.stateBadge()
	_, right := m.footerSpec()

	left := st(" T-encode ", colBlue, bg, true) + st("· "+m.sectionName()+" ", colText, bg, false)
	r := ""
	if right != "" {
		r += st(right, colMuted, bg, false)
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
	bg := colMantle
	keyStyle := lipgloss.NewStyle().Background(bg).Foreground(colBlue).Bold(true)
	bracketStyle := lipgloss.NewStyle().Background(bg).Foreground(colSubtle)
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(colDim)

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

func (m *model) stateBadge() (string, color.Color) {
	if m.picker != nil {
		switch {
		case m.picker.probing:
			return "OPENING", colYellow
		case m.picker.editing:
			return "EDITING", colGreen
		default:
			return "READY", colCyan
		}
	}
	switch m.state {
	case stateSettings:
		if m.confirmOverwrite {
			return "CONFIRM", colYellow
		}
		if m.editing {
			return "EDITING", colGreen
		}
		return "READY", colCyan
	case stateCut:
		if m.confirmOverwrite {
			return "CONFIRM", colYellow
		}
		if m.cutEditing {
			return "EDITING", colGreen
		}
		return "READY", colCyan
	case stateEncoding:
		if m.job == jobCut {
			return "CUTTING", colYellow
		}
		return "ENCODING", colYellow
	case stateCanceling:
		return "CANCELING", colOrange
	case stateComplete:
		return "COMPLETE", colGreen
	case stateFailed:
		return "FAILED", colRed
	default:
		return "READY", colCyan
	}
}

func (m *model) sectionName() string {
	if m.picker != nil {
		return "open video"
	}
	switch m.state {
	case stateHome:
		return "home"
	case stateDefaults:
		return "settings"
	case stateHelp:
		return "help"
	case stateCut:
		return "cut"
	case stateEncoding, stateCanceling:
		if m.job == jobCut {
			return "cutting"
		}
		return "encoding"
	case stateComplete:
		return "complete"
	case stateFailed:
		return "failed"
	default:
		return "settings"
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
		return []footerHint{{"↑/↓", "move"}, {"←/→", "change"}, {"esc", "back"}, {"q", "quit"}}, fmt.Sprintf(" %d/%d ", m.defaultsFocus+1, defRowCount)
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

	border := lipgloss.NewStyle().Foreground(borderColor).Background(colBase)
	titleStyle := lipgloss.NewStyle().Foreground(titleColor).Background(colBase).Bold(true)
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
		bg := color.Color(colBase)
		if i == activeLine {
			bg = colRowBg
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

var homeItems = []struct {
	label string
	desc  string
}{
	{"Encode a video", "pick a video file and encode it"},
	{"Cut a video", "cut out a clip, no re-encode"},
	{"Settings", "defaults for new videos"},
	{"Help", "keys and quick guide"},
	{"Quit", "close T-encode"},
}

func (m *model) homeHeader(withLogo bool) []string {
	bw := m.blockWidth()
	var lines []string
	if withLogo {
		lines = append(lines, logoLines(bw)...)
		lines = append(lines, fitANSI("", bw, colBase))
	} else {
		lines = append(lines, centerANSI(st("T-encode", colBright, colBase, true), bw, colBase))
	}
	lines = append(lines, centerANSI(st("terminal video encoder", colMuted, colBase, false), bw, colBase))
	return lines
}

func (m *model) homePanel() []string {
	iw := m.innerWidth()
	rows := make([]string, 0, len(homeItems))
	for i, item := range homeItems {
		active := i == m.homeCursor
		bg := color.Color(colBase)
		if active {
			bg = colRowBg
		}
		fg := color.Color(colText)
		if active {
			fg = colBright
		}
		row := focusPrefix(active, bg) +
			st(fmt.Sprintf("%-18s", item.label), fg, bg, active) +
			bgSpaces(2, bg) +
			st(item.desc, colMuted, bg, false)
		rows = append(rows, fitANSI(row, iw, bg))
	}
	return m.renderPanel("Menu", colBlue, colBorder, rows, m.homeCursor)
}

func (m *model) renderHomeView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.homePanel()
	fixed := 2 + 1 + len(panel) // header without wordmark, blank row, panel
	withLogo := m.useLogo(fixed, bodyRows)
	lines := m.homeHeader(withLogo)
	lines = append(lines, fitANSI("", bw, colBase))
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
	}
}

func (m *model) defaultRow(row int) string {
	active := m.defaultsFocus == row
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(colText)
	if active {
		labelStyle = labelStyle.Foreground(colBright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, defaultLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.defaultValue(row, vw, active), vw, bg)
	return focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) defaultValue(row, vw int, active bool) string {
	d := m.defaults
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	switch row {
	case defFormat:
		return cycleValue(d.format, colCyan, vw, active, true)
	case defEncoder:
		for _, opt := range m.catalog.EncodersForFormat(d.format) {
			if opt.Name == d.encoder {
				return cycleValue(opt.Label, colBlue, vw, active, false)
			}
		}
		return st(ansi.Truncate("no encoder for ."+d.format+" in this FFmpeg build", vw, "…"), colRed, bg, false)
	case defScale:
		return cycleValue(d.scale, colBright, vw, active, false)
	case defAudio:
		return cycleValue(d.audioBitrate, colBright, vw, active, false)
	case defTwoPass:
		state, fg := "off", color.Color(colMuted)
		if d.twoPass {
			state, fg = "on", colGreen
		}
		return cycleValue(state, fg, vw, active, d.twoPass)
	}
	return ""
}

func (m *model) defaultsPanel() []string {
	rows := make([]string, 0, defRowCount)
	for row := 0; row < defRowCount; row++ {
		rows = append(rows, m.defaultRow(row))
	}
	return m.renderPanel("Defaults", colBlue, colBorder, rows, m.defaultsFocus)
}

func (m *model) renderDefaultsView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.defaultsPanel()
	note := centeredNote("• ", colCyan, "These defaults are used for the next video you open.", colMuted, bw)
	fixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(fixed+len(note), bodyRows)
	notesBudget := bodyRows - fixed
	if withLogo {
		notesBudget -= logoHeight
	}
	notes := fitNoteGroups(notesBudget, bw, note)
	lines := m.pageHeader(withLogo, "Settings", "defaults for new videos")
	lines = append(lines, fitANSI("", bw, colBase))
	lines = append(lines, panel...)
	lines = append(lines, notes...)
	return lines
}

var helpTopics = []struct{ label, text string }{
	{"Encode", "Home → Encode a video, or: T-encode FILE"},
	{"Cut", "Home → Cut a video: trim a clip, no re-encode"},
	{"Home", "↑/↓ move · Enter open · q quit"},
	{"Settings", "Home → Settings: defaults for new videos"},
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
		row := st("  "+fmt.Sprintf("%-9s ", topic.label), colCyan, colBase, false) +
			st(topic.text, colText, colBase, false)
		rows = append(rows, fitANSI(row, iw, colBase))
	}
	return m.renderPanel("Help", colBlue, colBorder, rows, -1)
}

func (m *model) renderHelpView() []string {
	bw := m.blockWidth()
	bodyRows := m.editorBodyRows()
	panel := m.helpPanel()
	fixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(fixed, bodyRows)
	lines := m.pageHeader(withLogo, "Help", "keys and quick guide")
	lines = append(lines, fitANSI("", bw, colBase))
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
	lines = append(lines, fitANSI("", bw, colBase))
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
	return m.renderPanel("Cut", colBlue, colBorder, rows, m.cutFocus)
}

func (m *model) startCutRow() string {
	active := m.cutFocus == cutRowGo
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	line := focusPrefix(active, bg) + st("▸ Start Cut", colGreen, bg, true)
	if active {
		line += st("   press enter to cut", colMuted, bg, false)
	}
	return fitANSI(line, m.innerWidth(), bg)
}

func (m *model) cutRow(row int) string {
	active := m.cutFocus == row
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(colText)
	if active {
		labelStyle = labelStyle.Foreground(colBright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, cutLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.cutValue(row, vw, active), vw, bg)
	return focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) cutValue(row, vw int, active bool) string {
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	if row == cutRowOutput {
		if m.cutEditing && m.cutEditRow == cutRowOutput {
			return fitANSI(m.cutOutputInput.View(), vw, bg)
		}
		txt := ellipsizeMiddle(m.cutOutputInput.Value(), vw)
		if active {
			return st(txt, colBright, bg, true)
		}
		return st(txt, colText, bg, false)
	}

	bracketFg := color.Color(colMuted)
	bracketBold := false
	if active {
		bracketFg = colBlue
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
	inner, fg, bold := val, color.Color(colBright), true
	if inner == "" {
		inner, fg, bold = placeholder, colMuted, false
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
		rangeNote = centeredNote("! ", colRed, rerr.Error(), colText, bw)
	case rawStart == "" && rawEnd == "":
		rangeNote = centeredNote("• ", colCyan, "Set Start or End, or both. Leave one blank to cut from the start or to the end.", colMuted, bw)
	default:
		rangeNote = centeredNote("CUT  ", colBlue,
			fmt.Sprintf("%s → %s · %s clip · no re-encode", formatCutClock(start), formatCutClock(end), formatClipLength(end-start)),
			colMuted, bw)
	}
	hint = centeredNote("• ", colCyan, "Fast cut: no re-encode, starts at the nearest keyframe before Start; the file can be longer than requested.", colMuted, bw)

	// Avoid printing the same validation error twice (live input error + status).
	if !(m.status.kind == statusError && rerr != nil && m.status.text == rerr.Error()) {
		switch m.status.kind {
		case statusError:
			status = centeredNote("! ", colRed, m.status.text, colText, bw)
		case statusNotice:
			status = centeredNote("! ", colYellow, m.status.text, colText, bw)
		case statusInfo:
			status = centeredNote("• ", colCyan, m.status.text, colText, bw)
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
	return m.renderPanel("Settings", colBlue, colBorder, rows, m.focus)
}

// focusPrefix marks the focused list row with a small bar.
func focusPrefix(active bool, bg color.Color) string {
	if active {
		return st("▌ ", colBlue, bg, true)
	}
	return bgSpaces(focusPrefixWidth, bg)
}

func (m *model) settingRow(row int) string {
	active := m.focus == row
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	labelStyle := lipgloss.NewStyle().Background(bg).Foreground(colText)
	if active {
		labelStyle = labelStyle.Foreground(colBright).Bold(true)
	}
	label := labelStyle.Render(fmt.Sprintf("%-*s ", settingLabelWidth, settingLabels[row]))
	vw := m.valueWidth()
	value := fitANSI(m.settingValue(row, vw, active), vw, bg)
	return focusPrefix(active, bg) + label + value + lipgloss.NewStyle().Background(bg).Render(" ")
}

func (m *model) startRow() string {
	active := m.focus == rowStart
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	line := focusPrefix(active, bg) + st("▸ Start Encode", colGreen, bg, true)
	if active {
		line += st("   press enter to encode", colMuted, bg, false)
	}
	return fitANSI(line, m.innerWidth(), bg)
}

func cycleValue(text string, fg color.Color, width int, active, bold bool) string {
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	arrow := color.Color(colMuted)
	if active {
		arrow = colBlue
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
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}

	switch row {
	case rowFormat:
		return cycleValue(m.format, colCyan, vw, active, true)

	case rowEncoder:
		opts := m.catalog.EncodersForFormat(m.format)
		if len(opts) == 0 {
			return st(ansi.Truncate("no encoder for ."+m.format+" in this FFmpeg build", vw, "…"), colRed, bg, false)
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
		return cycleValue(label, colBlue, vw, active, false)

	case rowGoal:
		return m.goalValue(vw, active)

	case rowScale:
		return cycleValue(m.scale, colBright, vw, active, false)

	case rowAudio:
		val := cycleValue(m.audioBitrate, colBright, vw, active, false)
		if !m.media.HasAudio {
			val += st("  no audio track", colMuted, bg, false)
		}
		return val

	case rowTwoPass:
		state := "off"
		fg := color.Color(colMuted)
		if m.twoPass {
			state, fg = "on", colGreen
		}
		val := cycleValue(state, fg, vw, active, m.twoPass)
		if !m.twoPassApplicable() {
			val += st("  inactive · needs Goal + libx264/x265", colMuted, bg, false)
		}
		return val

	case rowOutput:
		if m.editing && m.editRow == rowOutput {
			return fitANSI(m.outputInput.View(), vw, bg)
		}
		path := m.outputInput.Value()
		txt := ellipsizeMiddle(path, vw)
		if active {
			return st(txt, colBright, bg, true)
		}
		return st(txt, colText, bg, false)
	}
	return ""
}

func (m *model) goalValue(vw int, active bool) string {
	bg := color.Color(colBase)
	if active {
		bg = colRowBg
	}
	bracketFg := color.Color(colMuted)
	bracketBold := false
	if active {
		bracketFg = colBlue
		bracketBold = true
	}
	if m.editing && m.editRow == rowGoal {
		val := strings.TrimSpace(m.goalInput.Value())
		out := st("[ ", bracketFg, bg, bracketBold) + m.goalInput.View() + st(" ]", bracketFg, bg, bracketBold)
		if val != "" {
			out += st(" MB", colMuted, bg, false)
		}
		return out
	}
	val := strings.TrimSpace(m.goalInput.Value())
	inner := val
	fg := color.Color(colBright)
	bold := true
	if inner == "" {
		inner = "blank = CRF"
		fg = colMuted
		bold = false
	}
	// Brackets hug the value when idle; editing keeps a fixed field width.
	field := st(ansi.Truncate(inner, maxInt(1, vw-6), "…"), fg, bg, bold)
	out := st("[ ", bracketFg, bg, bracketBold) + field + st(" ]", bracketFg, bg, bracketBold)
	if val != "" {
		out += st(" MB", colMuted, bg, false)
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
		planOrErr = centeredNote("! ", colRed, gerr.Error(), colText, bw)
	} else {
		plan, err := MakePlan(m.previewConfig(goal), m.catalog.Available)
		if err != nil {
			planOrErr = centeredNote("! ", colRed, err.Error(), colText, bw)
		} else {
			planOrErr = centeredNote("PLAN  ", colBlue, planSummaryText(plan), colMuted, bw)
			if plan.Bitrate.Warning != "" {
				warning = centeredNote("! ", colYellow, plan.Bitrate.Warning, colText, bw)
			}
		}
	}

	// Avoid printing the same validation error twice (live input error + status).
	if !(m.status.kind == statusError && gerr != nil && m.status.text == gerr.Error()) {
		switch m.status.kind {
		case statusError:
			status = centeredNote("! ", colRed, m.status.text, colText, bw)
		case statusNotice:
			status = centeredNote("! ", colYellow, m.status.text, colText, bw)
		case statusInfo:
			status = centeredNote("• ", colCyan, m.status.text, colText, bw)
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
		fitANSI(st("  "+path, colBright, colBase, true), iw, colBase),
		fitANSI("", iw, colBase),
		fitANSI(st("  This file already exists. Overwrite it?", colText, colBase, false), iw, colBase),
		fitANSI(st("  Press y to overwrite, or n / esc to keep it.", colMuted, colBase, false), iw, colBase),
	}
	panel := m.renderPanel("Overwrite existing file?", colYellow, colYellow, rows, -1)
	withLogo := m.useLogo(2+1+len(panel), m.editorBodyRows())
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, colBase))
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
		warning = centeredNote("! ", colYellow, m.plan.Bitrate.Warning, colText, bw)
	}

	compactFixed := 2 + 1 + len(panel)
	withLogo := m.useLogo(compactFixed+len(warning), bodyRows)
	notesBudget := bodyRows - compactFixed
	if withLogo {
		notesBudget -= logoHeight
	}
	warning = fitNoteGroups(notesBudget, bw, warning)

	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, colBase))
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
		st(ellipsizeMiddle(filepath.Base(cfg.InputPath), srcMax), colText, colBase, false) +
		st("  →  ", colCyan, colBase, false) +
		st(ellipsizeMiddle(filepath.Base(cfg.OutputPath), dstMax), colBright, colBase, true)
	rows = append(rows, fitANSI(row, iw, colBase))

	// Settings summary.
	rows = append(rows, fitANSI(st("  "+encodingSummary(m.plan), colMuted, colBase, false), iw, colBase))
	rows = append(rows, fitANSI("", iw, colBase))

	// Pass heading with canceling indicator.
	passText := "  Encoding video"
	if m.encodingPasses > 1 {
		passText = fmt.Sprintf("  Pass %d of %d", m.encodingPass, m.encodingPasses)
	}
	left := st(passText, colCyan, colBase, true)
	right := ""
	if m.state == stateCanceling {
		right = st("stopping ffmpeg… ", colOrange, colBase, true)
	}
	rows = append(rows, joinSides(left, right, iw, colBase))

	// Progress bar.
	bar := m.progress.ViewAs(m.percent)
	rows = append(rows, fitANSI(" "+bar+" ", iw, colBase))
	rows = append(rows, fitANSI("", iw, colBase))

	// Live statistics, centered.
	rows = append(rows, m.progressStatsRow())

	// Output path.
	outPath := ellipsizeMiddle(cfg.OutputPath, maxInt(8, iw-12))
	rows = append(rows, fitANSI(st("  Output  ", colMuted, colBase, false)+st(outPath, colText, colBase, false), iw, colBase))

	return m.renderPanel("Encoding", colYellow, colBorder, rows, -1)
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
	stats := st("Speed ", colMuted, colBase, false) + st(speed, colCyan, colBase, true) +
		st("    Elapsed ", colMuted, colBase, false) + st(formatClock(m.elapsed.Seconds()), colBright, colBase, true) +
		st("    ETA ", colMuted, colBase, false) + st(eta, colBright, colBase, true)
	return centerANSI(stats, m.innerWidth(), colBase)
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
		st(ellipsizeMiddle(filepath.Base(cfg.InputPath), srcMax), colText, colBase, false) +
		st("  →  ", colCyan, colBase, false) +
		st(ellipsizeMiddle(filepath.Base(cfg.OutputPath), dstMax), colBright, colBase, true)
	rows = append(rows, fitANSI(row, iw, colBase))

	// Cut summary: range, clip length, and the fact that streams are copied.
	summary := fmt.Sprintf("%s → %s · %s clip · no re-encode",
		formatCutClock(cfg.Start), formatCutClock(cfg.End), formatClipLength(cfg.ClipLength))
	rows = append(rows, fitANSI(st("  "+summary, colMuted, colBase, false), iw, colBase))
	rows = append(rows, fitANSI("", iw, colBase))

	// Heading with canceling indicator.
	left := st("  Cutting video", colCyan, colBase, true)
	right := ""
	if m.state == stateCanceling {
		right = st("stopping ffmpeg… ", colOrange, colBase, true)
	}
	rows = append(rows, joinSides(left, right, iw, colBase))

	// Progress bar.
	bar := m.progress.ViewAs(m.percent)
	rows = append(rows, fitANSI(" "+bar+" ", iw, colBase))
	rows = append(rows, fitANSI("", iw, colBase))

	// Live statistics, centered.
	rows = append(rows, m.progressStatsRow())

	// Output path.
	outPath := ellipsizeMiddle(cfg.OutputPath, maxInt(8, iw-12))
	rows = append(rows, fitANSI(st("  Output  ", colMuted, colBase, false)+st(outPath, colText, colBase, false), iw, colBase))

	return m.renderPanel("Cutting", colYellow, colBorder, rows, -1)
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
	row0 := st("  ✓ ", colGreen, colBase, true) +
		st(doneLabel, colBright, colBase, true) +
		st("  ·  "+formatClock(res.Elapsed.Seconds())+" elapsed", colMuted, colBase, false)
	rows = append(rows, fitANSI(row0, iw, colBase))
	rows = append(rows, fitANSI("", iw, colBase))

	labelW := 13
	valW := iw - labelW - 3
	if valW < 8 {
		valW = 8
	}
	addRow := func(label, value string, fg color.Color, bold bool) {
		lbl := st(fmt.Sprintf("  %-*s", labelW, label), colMuted, colBase, false)
		val := st(ellipsizeMiddle(value, valW), fg, colBase, bold)
		rows = append(rows, fitANSI(lbl+" "+fitANSI(val, valW, colBase), iw, colBase))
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
				lbl := st(fmt.Sprintf("  %-*s", labelW, label), colMuted, colBase, false)
				val := fitANSI(st(chunk, colBright, colBase, false), valW, colBase)
				rows = append(rows, fitANSI(lbl+" "+val, iw, colBase))
			} else {
				rows = append(rows, fitANSI(st(indent+chunk, colBright, colBase, false), iw, colBase))
			}
		}
	}

	addPathRow("Output path", res.OutputPath)
	addRow("Final size", formatBytes(res.OutputSize), colCyan, true)

	if cut {
		cc := m.cutPlan.Config
		addRow("Clip", fmt.Sprintf("%s → %s · %s", formatCutClock(cc.Start), formatCutClock(cc.End), formatClipLength(cc.ClipLength)), colText, false)
		if res.OutputDuration > 0 {
			fileVal := formatCutClock(res.OutputDuration)
			if extra := res.OutputDuration - cc.ClipLength; extra > 0.05 {
				fileVal += fmt.Sprintf(" · +%s lead-in", formatClipLength(extra))
			}
			addRow("File length", fileVal, colText, false)
		}
	} else if cfg.GoalMB > 0 {
		targetBytes := int64(math.Round(cfg.GoalMB * bytesPerMB))
		delta := res.OutputSize - targetBytes
		switch {
		case delta > 0:
			addRow("Target size", fmt.Sprintf("%s goal · over by %s", formatBytes(targetBytes), formatBytes(delta)), colOrange, true)
		case delta < 0:
			addRow("Target size", fmt.Sprintf("%s goal · under by %s", formatBytes(targetBytes), formatBytes(-delta)), colGreen, false)
		default:
			addRow("Target size", formatBytes(targetBytes)+" goal · on target", colGreen, false)
		}
	} else {
		addRow("Target size", "not set · quality (CRF) mode", colMuted, false)
	}

	if m.media.SizeBytes > 0 {
		saved := (1 - float64(res.OutputSize)/float64(m.media.SizeBytes)) * 100
		if res.OutputSize <= m.media.SizeBytes {
			fg := color.Color(colGreen)
			if saved < 0.05 {
				fg = colMuted
			}
			addRow("Saved", fmt.Sprintf("%.1f%% vs original (%s → %s)", saved, formatBytes(m.media.SizeBytes), formatBytes(res.OutputSize)), fg, false)
		} else {
			addRow("Saved", fmt.Sprintf("%.1f%% vs original (%s larger)", saved, formatBytes(res.OutputSize-m.media.SizeBytes)), colOrange, false)
		}
	} else {
		addRow("Saved", "n/a · original size unknown", colMuted, false)
	}
	timeLabel := "Encode time"
	panelTitle := "Encode complete"
	if cut {
		timeLabel = "Cut time"
		panelTitle = "Cut complete"
	}
	addRow(timeLabel, formatClock(res.Elapsed.Seconds()), colText, false)

	panel := m.renderPanel(panelTitle, colGreen, colBorder, rows, -1)
	withLogo := m.useLogo(2+1+len(panel), m.editorBodyRows())
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, colBase))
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
	noteColor := color.Color(colMuted)
	if m.result.CleanupErr != nil {
		note = fmt.Sprintf("The partial output could not be removed: %v. Your source file is unchanged.", m.result.CleanupErr)
		noteColor = colOrange
	}
	noteLines := centeredNote("", colBase, note, noteColor, bw)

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
			rows = append(rows, fitANSI(st("  ✗ ", colRed, colBase, true)+st(part, colBright, colBase, true), iw, colBase))
		} else {
			rows = append(rows, fitANSI("    "+st(part, colBright, colBase, true), iw, colBase))
		}
	}
	if hasDetail && nDetail > 0 {
		rows = append(rows, fitANSI("", iw, colBase))
		rows = append(rows, fitANSI(st("  ffmpeg output", colMuted, colBase, false), iw, colBase))
		for _, part := range detailLines[len(detailLines)-nDetail:] {
			rows = append(rows, fitANSI("    "+st(part, colText, colBase, false), iw, colBase))
		}
	}
	panelTitle := "Encode failed"
	if cut {
		panelTitle = "Cut failed"
	}
	panel := m.renderPanel(panelTitle, colRed, colBorder, rows, -1)
	lines := m.dashboardHeader(withLogo)
	lines = append(lines, fitANSI("", bw, colBase))
	lines = append(lines, panel...)
	lines = append(lines, keptNotes...)
	return lines
}
