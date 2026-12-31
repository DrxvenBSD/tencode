package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func makePickerTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("b_clip.mp4", []byte("not a real video"))
	write("A_clip.MKV", make([]byte, 2048))
	write("notes.txt", []byte("ignore me"))
	write(".hidden.mp4", []byte("hidden"))
	write("adirextra/other.webm", []byte("x"))
	write("zdir/inner.mov", []byte("x"))
	return dir
}

func newPickerUI(t *testing.T, dir string, w, h int) *model {
	t.Helper()
	m := newPickerModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func pickerIndex(m *model, kind int, name string) int {
	for i, e := range m.picker.entries {
		if e.kind == kind && e.name == name {
			return i
		}
	}
	return -1
}

func pickerMoveTo(t *testing.T, m *model, kind int, name string) {
	t.Helper()
	idx := pickerIndex(m, kind, name)
	if idx < 0 {
		t.Fatalf("%q not found in picker entries %v", name, m.picker.entries)
	}
	for m.picker.cursor < idx {
		pressDown(m)
	}
	for m.picker.cursor > idx {
		pressUp(m)
	}
}

func TestPickerListsFoldersAndVideos(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)
	ps := m.picker
	if ps == nil {
		t.Fatal("picker state missing")
	}
	if !sameFilePath(ps.dir, dir) {
		t.Fatalf("start dir = %q, want %q", ps.dir, dir)
	}

	wantNames := []struct {
		kind int
		name string
	}{
		{entryParent, ".."},
		{entryDir, "adirextra"},
		{entryDir, "zdir"},
		{entryFile, "A_clip.MKV"},
		{entryFile, "b_clip.mp4"},
	}
	if len(ps.entries) != len(wantNames) {
		t.Fatalf("entries = %d (%v), want %d", len(ps.entries), ps.entries, len(wantNames))
	}
	for i, want := range wantNames {
		if ps.entries[i].kind != want.kind || ps.entries[i].name != want.name {
			t.Errorf("entry %d = {%d %q}, want {%d %q}", i, ps.entries[i].kind, ps.entries[i].name, want.kind, want.name)
		}
	}

	if title := m.View().WindowTitle; !strings.Contains(title, "open video") {
		t.Errorf("WindowTitle = %q, want open video", title)
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ▶ open video",
		"● READY",
		"█████",
		"Open a video",
		"╭─ Open video ",
		"↑ ../",
		"▸ adirextra" + string(filepath.Separator),
		"▸ zdir" + string(filepath.Separator),
		"A_clip.MKV",
		"2.0 KB",
		"b_clip.mp4",
		" 1/5 ",
		"[↑/↓] move  [←] parent  [enter] open  [/] path  [esc] back  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("picker view missing %q:\n%s", want, plain)
		}
	}
	for _, unwanted := range []string{"notes.txt", ".hidden.mp4"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("picker view should not list %q:\n%s", unwanted, plain)
		}
	}
	lines := strings.Split(plain, "\n")
	if !strings.Contains(lines[0], "T-encode · ▶ open video") || !strings.Contains(lines[0], "● READY") {
		t.Errorf("header missing section or state badge: %q", lines[0])
	}
	for i, line := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(line, "~") {
			t.Errorf("body row %d should not have a tilde column: %q", i+1, line)
		}
	}
	if strings.Contains(plain, "NORMAL") || strings.Contains(plain, "INSERT") {
		t.Errorf("picker should not show editor modes:\n%s", plain)
	}

	// Compact terminal still shows the picker and all key hints.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"╭─ Open video ", "adirextra", "b_clip.mp4", "[↑/↓] move  [←] parent  [enter] open  [/] path  [esc] back"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 picker missing %q:\n%s", want, plain)
		}
	}
}

func TestPickerNavigationAndProbeErrors(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)
	ps := m.picker

	// Letter keys are not shortcuts: j/k/h/l and ':' do nothing in the picker.
	for _, r := range []rune{'j', 'k', 'h', 'l'} {
		pressRune(m, r)
	}
	if ps.cursor != 0 || !sameFilePath(ps.dir, dir) || ps.editing {
		t.Errorf("letter keys should not navigate the picker: cursor=%d dir=%q editing=%v", ps.cursor, ps.dir, ps.editing)
	}
	pressRune(m, ':')
	if ps.editing {
		t.Error(": should not open the path field")
	}

	// Enter on a folder opens it; Left goes back and lands on that folder.
	pickerMoveTo(t, m, entryDir, "adirextra")
	pressEnter(m)
	if !sameFilePath(ps.dir, filepath.Join(dir, "adirextra")) {
		t.Fatalf("after enter on folder, dir = %q", ps.dir)
	}
	if pickerIndex(m, entryFile, "other.webm") < 0 {
		t.Fatalf("adirextra should list other.webm, got %v", ps.entries)
	}
	pressLeft(m)
	if !sameFilePath(ps.dir, dir) {
		t.Fatalf("after Left, dir = %q, want %q", ps.dir, dir)
	}
	if e := ps.entries[ps.cursor]; e.kind != entryDir || e.name != "adirextra" {
		t.Errorf("cursor after coming back up = %+v, want adirextra", e)
	}

	// Right opens a folder too.
	pickerMoveTo(t, m, entryDir, "zdir")
	pressRight(m)
	if !sameFilePath(ps.dir, filepath.Join(dir, "zdir")) {
		t.Fatalf("after Right on folder, dir = %q", ps.dir)
	}

	// Enter on a video starts a probe; the view shows OPENING.
	pickerMoveTo(t, m, entryFile, "inner.mov")
	cmd := pressEnter(m)
	if !ps.probing || cmd == nil {
		t.Fatalf("enter on video should start a probe (probing=%v, cmd nil=%v)", ps.probing, cmd == nil)
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"● OPENING", " opening ", "[esc] cancel  [q] quit", "Opening inner.mov…"} {
		if !strings.Contains(plain, want) {
			t.Errorf("probing view missing %q:\n%s", want, plain)
		}
	}
	// Keys other than quit are ignored while the probe runs.
	pressDown(m)
	if ps.cursor != 1 {
		t.Errorf("cursor moved during probe: %d", ps.cursor)
	}

	// The real probe of a fake file fails and the picker stays open.
	msg := cmd()
	probe, ok := msg.(probeDoneMsg)
	if !ok {
		t.Fatalf("probe cmd returned %T, want probeDoneMsg", msg)
	}
	if probe.err == nil {
		t.Fatal("probing a fake video file should fail")
	}
	m.Update(msg)
	if m.picker == nil || ps.probing || ps.err == "" {
		t.Fatalf("failed probe should stay in picker with an error (picker nil=%v, probing=%v, err=%q)", m.picker == nil, ps.probing, ps.err)
	}
	plain = assertScreenShape(t, m, 100, 32)
	if !strings.Contains(plain, "! ") || !strings.Contains(plain, "inner.mov") {
		t.Errorf("failed probe should show the error note:\n%s", plain)
	}
	// Moving clears the error.
	pressUp(m)
	if ps.err != "" {
		t.Errorf("moving should clear the error, got %q", ps.err)
	}

	// Enter on ".." goes up and selects the folder we came from.
	pickerMoveTo(t, m, entryParent, "..")
	pressEnter(m)
	if !sameFilePath(ps.dir, dir) {
		t.Fatalf("after enter on .., dir = %q, want %q", ps.dir, dir)
	}
	if e := ps.entries[ps.cursor]; e.kind != entryDir || e.name != "zdir" {
		t.Errorf("cursor after going up = %+v, want zdir", e)
	}
}

func TestPickerProbeSuccessOpensSettings(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)
	pickerMoveTo(t, m, entryFile, "b_clip.mp4")
	cmd := pressEnter(m)
	if cmd == nil || !m.picker.probing {
		t.Fatal("enter on a video should start a probe")
	}

	media := uiMedia(dir)
	media.InputPath = filepath.Join(dir, "b_clip.mp4")
	media.FileName = "b_clip.mp4"
	m.Update(probeDoneMsg{path: media.InputPath, media: media})
	if m.picker != nil {
		t.Fatal("successful probe should leave the picker")
	}
	if m.state != stateSettings || m.focus != rowFormat {
		t.Fatalf("state=%v focus=%d, want settings at Format", m.state, m.focus)
	}
	if got, want := m.outputInput.Value(), autoOutputPath(media.InputPath, "mp4"); got != want {
		t.Errorf("output path = %q, want %q", got, want)
	}
	if m.format != "mp4" || m.encoder != "libx264" || m.scale != "original" || m.audioBitrate != "128k" || m.twoPass {
		t.Errorf("form defaults not reset: format=%q encoder=%q scale=%q audio=%q twoPass=%v", m.format, m.encoder, m.scale, m.audioBitrate, m.twoPass)
	}
	if !strings.Contains(m.View().WindowTitle, "b_clip.mp4") {
		t.Errorf("WindowTitle = %q", m.View().WindowTitle)
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"T-encode · ▶ encode", " 1/8 ● READY", "b_clip.mp4", "╭─ Settings ", "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home  [q] quit", "PLAN  CRF 23 quality"} {
		if !strings.Contains(plain, want) {
			t.Errorf("settings view after pick missing %q:\n%s", want, plain)
		}
	}

	// A stale probe result must not reset the form.
	m.goalInput.SetValue("12")
	m.Update(probeDoneMsg{path: media.InputPath, media: media})
	if m.picker != nil || m.goalInput.Value() != "12" {
		t.Errorf("stale probe result changed the form: goal=%q", m.goalInput.Value())
	}

	// The picked video builds a valid encode plan like a file given on the
	// command line: same input, default output next to it, CPU encoder.
	plan, err := m.prepareStartPlan()
	if err != nil {
		t.Fatalf("prepareStartPlan after pick: %v", err)
	}
	if plan.Config.InputPath != media.InputPath {
		t.Errorf("plan input = %q, want %q", plan.Config.InputPath, media.InputPath)
	}
	if want := autoOutputPath(media.InputPath, "mp4"); plan.Config.OutputPath != want {
		t.Errorf("plan output = %q, want %q", plan.Config.OutputPath, want)
	}
	if plan.Encoder.Name != "libx264" || plan.Config.GoalMB != 12 || plan.Passes != 1 || plan.UseTwoPass {
		t.Errorf("plan = encoder %q goal %v passes %d two-pass %v", plan.Encoder.Name, plan.Config.GoalMB, plan.Passes, plan.UseTwoPass)
	}
	if plan.Bitrate.VideoKbps <= 0 {
		t.Errorf("plan video bitrate = %d, want > 0", plan.Bitrate.VideoKbps)
	}
}

func TestPickerPathInput(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)
	ps := m.picker

	// "/" opens the path field.
	pressRune(m, '/')
	if !ps.editing {
		t.Fatal("/ should start path editing")
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"● EDITING", " path ", "folder or video path", "[enter] open  [esc] cancel  [←/→] cursor  [ctrl+c] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("path edit view missing %q:\n%s", want, plain)
		}
	}

	// Esc cancels and stays in the same folder.
	pressEscape(m)
	if ps.editing || !sameFilePath(ps.dir, dir) {
		t.Fatalf("esc should cancel editing: editing=%v dir=%q", ps.editing, ps.dir)
	}

	// A relative folder path opens that folder.
	pressRune(m, '/')
	pressText(m, "zdir")
	pressEnter(m)
	if ps.editing {
		t.Fatalf("enter should close the path field, err=%q", ps.err)
	}
	if !sameFilePath(ps.dir, filepath.Join(dir, "zdir")) {
		t.Fatalf("typed folder opened %q, want zdir", ps.dir)
	}
	if pickerIndex(m, entryFile, "inner.mov") < 0 {
		t.Fatalf("zdir should list inner.mov: %v", ps.entries)
	}

	// A missing path keeps the field open and shows the error.
	pressRune(m, '/')
	pressText(m, "does-not-exist")
	pressEnter(m)
	if !ps.editing || !strings.Contains(ps.err, "Path not found") {
		t.Fatalf("missing path: editing=%v err=%q", ps.editing, ps.err)
	}
	plain = assertScreenShape(t, m, 100, 32)
	if !strings.Contains(plain, "Path not found") {
		t.Errorf("view should show the path error:\n%s", plain)
	}
	pressEscape(m)
	if ps.editing || ps.err != "" {
		t.Errorf("esc should clear the path error: editing=%v err=%q", ps.editing, ps.err)
	}

	// A quoted absolute file path starts a probe.
	file := filepath.Join(dir, "b_clip.mp4")
	pressRune(m, '/')
	pressText(m, `"`+file+`"`)
	cmd := pressEnter(m)
	if !ps.probing || cmd == nil {
		t.Fatalf("typed file path should probe (probing=%v cmd nil=%v)", ps.probing, cmd == nil)
	}
	m.Update(probeDoneMsg{path: file, err: os.ErrInvalid})
	if ps.probing || ps.err == "" {
		t.Errorf("failed probe from typed path should return to the list with an error")
	}

	// "~" jumps to the home folder.
	pressRune(m, '~')
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if !sameFilePath(ps.dir, home) {
			t.Errorf("~ went to %q, want %q", ps.dir, home)
		}
	}
}

func TestPickerPathEditKeepsCmdlineOnSmallScreen(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 64, 20)
	ps := m.picker

	// Even a path whose error wraps into many lines must not push the
	// "/ <input>" command line off the screen at 64x20.
	pressRune(m, '/')
	pressText(m, strings.Repeat("q", 900))
	pressEnter(m)
	if !ps.editing || ps.err == "" {
		t.Fatalf("long missing path: editing=%v err length=%d", ps.editing, len(ps.err))
	}
	plain := assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "! ") {
		t.Errorf("64x20 path edit should show the error note:\n%s", plain)
	}
	cmdline := false
	for _, line := range strings.Split(plain, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "~"))
		if strings.HasPrefix(line, "/ ") {
			cmdline = true
			break
		}
	}
	if !cmdline {
		t.Errorf("64x20 path edit lost the command line:\n%s", plain)
	}

	// Esc returns to the list and clears the error.
	pressEscape(m)
	if ps.editing || ps.err != "" {
		t.Fatalf("esc after long path: editing=%v err=%q", ps.editing, ps.err)
	}
	if p := assertScreenShape(t, m, 64, 20); strings.Contains(p, "! ") {
		t.Errorf("error should be cleared after esc:\n%s", p)
	}
}

func TestPickerStartDirPrefersHomeOnDoubleClick(t *testing.T) {
	base := t.TempDir()
	appDir := filepath.Join(base, "tencode")
	home := filepath.Join(base, "home")
	videos := filepath.Join(base, "videos")
	for _, d := range []string{appDir, home, videos} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(appDir, "tencode.exe")

	if got := pickerStartDir(appDir, exe, home); !sameFilePath(got, home) {
		t.Errorf("double-click start dir = %q, want home %q", got, home)
	}
	if got := pickerStartDir(videos, exe, home); !sameFilePath(got, videos) {
		t.Errorf("terminal start dir = %q, want cwd %q", got, videos)
	}
	if got := pickerStartDir("", exe, home); !sameFilePath(got, home) {
		t.Errorf("empty cwd start dir = %q, want home %q", got, home)
	}
	if got := pickerStartDir(videos, "", ""); !sameFilePath(got, videos) {
		t.Errorf("no exe/home start dir = %q, want cwd %q", got, videos)
	}
}

func TestPickerScrollingAndSmallScreens(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("vid_%02d.mp4", i)
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, 1024), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := newPickerUI(t, dir, 64, 20)
	ps := m.picker
	// 64x20: the body is 17 rows; header, blank row, float borders and hints
	// leave 12 rows for the list.
	visible := m.pickerVisibleRows()
	if visible != 12 {
		t.Errorf("visible rows at 64x20 = %d, want 12", visible)
	}
	if plain := assertScreenShape(t, m, 64, 20); strings.Contains(plain, "█████") {
		t.Errorf("64x20 must not show the wordmark:\n%s", plain)
	}

	// Entry 0 is "..", so video vid_30 is entry 31.
	pressRepeat(m, tea.KeyDown, 31)
	if ps.cursor != 31 {
		t.Fatalf("cursor = %d, want 31", ps.cursor)
	}
	plain := assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "vid_30.mp4") || strings.Contains(plain, "vid_00.mp4") {
		t.Errorf("scrolled view should show vid_30.mp4 and hide vid_00.mp4:\n%s", plain)
	}
	if !strings.Contains(plain, " 32/41 ") {
		t.Errorf("statusline position should be 32/41:\n%s", plain)
	}

	// End, PageUp and Home move through long lists.
	pressSpecial(m, tea.KeyEnd)
	if ps.cursor != 40 {
		t.Errorf("end cursor = %d, want 40", ps.cursor)
	}
	plain = assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "vid_39.mp4") {
		t.Errorf("end view should show the last file:\n%s", plain)
	}
	pressSpecial(m, tea.KeyPgUp)
	if ps.cursor != 40-visible {
		t.Errorf("page up cursor = %d, want %d", ps.cursor, 40-visible)
	}
	pressSpecial(m, tea.KeyHome)
	if ps.cursor != 0 {
		t.Errorf("home cursor = %d, want 0", ps.cursor)
	}
	pressUp(m)
	if ps.cursor != 0 {
		t.Errorf("cursor at top = %d, want 0", ps.cursor)
	}

	// The list is capped at 12 rows, so the wordmark still fits on tall
	// terminals and is dropped on short ones.
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 32})
	plain = assertScreenShape(t, m, 80, 32)
	if !strings.Contains(plain, "█████") {
		t.Errorf("80x32 should show the wordmark:\n%s", plain)
	}
	if strings.Contains(plain, "vid_39.mp4") {
		t.Errorf("80x32 should not show more than %d list rows:\n%s", visible, plain)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	if plain := assertScreenShape(t, m, 64, 20); strings.Contains(plain, "█████") {
		t.Errorf("64x20 must drop the wordmark:\n%s", plain)
	}

	// Tiny terminals get the size guard, not a broken layout.
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	plain = assertScreenShape(t, m, 50, 15)
	if !strings.Contains(plain, "Terminal too small") {
		t.Errorf("tiny picker should show the size guard:\n%s", plain)
	}

	// Empty folder: parent entry only, with a helpful note.
	empty := t.TempDir()
	em := newPickerUI(t, empty, 64, 20)
	eplain := assertScreenShape(t, em, 64, 20)
	for _, want := range []string{"↑ ../", "No video files in this folder.", " 1/1 ", "[esc] back"} {
		if !strings.Contains(eplain, want) {
			t.Errorf("empty picker missing %q:\n%s", want, eplain)
		}
	}
	pressEnter(em)
	if em.picker == nil {
		t.Error("enter on an empty folder should keep the picker open")
	}
}

func TestUsageMentionsPicker(t *testing.T) {
	var out, errBuf strings.Builder
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit = %d, stderr = %q", code, errBuf.String())
	}
	for _, want := range []string{"T-encode [video-file]", "double-click tencode.exe", "home menu", "Keys (home):", "Keys (cut):", "Keys (picker):", "type a folder or video path", "copies the video and audio streams without re-encoding", "<name>_cut.<ext>"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("usage missing %q:\n%s", want, out.String())
		}
	}
	errBuf.Reset()
	if code := run([]string{"a.mp4", "b.mp4"}, &out, &errBuf); code != 2 {
		t.Errorf("two files exit = %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "expected exactly one video file") {
		t.Errorf("two files error = %q", errBuf.String())
	}
}

func TestPickerEscReturnsToHome(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)

	// Enter opens a folder; Esc then returns to the home page and remembers it.
	pickerMoveTo(t, m, entryDir, "adirextra")
	pressEnter(m)
	if cmd := pressEscape(m); cmd != nil {
		t.Errorf("esc in picker should not quit: %v", cmd)
	}
	if m.state != stateHome || m.picker != nil {
		t.Fatalf("esc in picker should go home: state=%v picker=%v", m.state, m.picker != nil)
	}
	if title := m.View().WindowTitle; title != "T-encode" {
		t.Errorf("home WindowTitle = %q, want T-encode", title)
	}
	if !sameFilePath(m.startDir, filepath.Join(dir, "adirextra")) {
		t.Errorf("startDir = %q, want opened folder", m.startDir)
	}
	// Enter on Encode a video reopens the picker in that folder.
	if cmd := pressEnter(m); cmd != nil {
		t.Errorf("encode item should not quit: %v", cmd)
	}
	if m.picker == nil || !sameFilePath(m.picker.dir, filepath.Join(dir, "adirextra")) {
		t.Fatalf("picker should reopen in the remembered folder: %+v", m.picker)
	}

	// Esc while probing stops waiting for the probe and stays in the list.
	pickerMoveTo(t, m, entryFile, "other.webm")
	cmd := pressEnter(m)
	if cmd == nil || !m.picker.probing {
		t.Fatal("enter on video should start a probe")
	}
	pressEscape(m)
	if m.picker == nil || m.picker.probing {
		t.Fatalf("esc during probe should cancel the probe: picker=%v probing=%v", m.picker != nil, m.picker != nil && m.picker.probing)
	}
	// A late probe result is ignored after canceling.
	m.Update(probeDoneMsg{path: filepath.Join(dir, "adirextra", "other.webm"), media: uiMedia(dir)})
	if m.picker == nil || m.picker.probing {
		t.Errorf("stale probe result should be ignored: picker=%v probing=%v", m.picker != nil, m.picker != nil && m.picker.probing)
	}
}

func TestCanceledProbeResultIsNotAdopted(t *testing.T) {
	dir := makePickerTree(t)
	m := newPickerUI(t, dir, 100, 32)

	// Start probing b_clip.mp4, cancel with Esc, then start probing A_clip.MKV.
	pickerMoveTo(t, m, entryFile, "b_clip.mp4")
	first := pressEnter(m)
	if first == nil || !m.picker.probing {
		t.Fatal("enter on b_clip.mp4 should start a probe")
	}
	pressEscape(m)
	if m.picker.probing {
		t.Fatal("esc should cancel the probe")
	}
	pickerMoveTo(t, m, entryFile, "A_clip.MKV")
	second := pressEnter(m)
	if second == nil || !m.picker.probing {
		t.Fatal("enter on A_clip.MKV should start a second probe")
	}

	// The canceled probe's result arrives late and must be ignored.
	stale := first()
	if _, ok := stale.(probeDoneMsg); !ok {
		t.Fatalf("first probe returned %T, want probeDoneMsg", stale)
	}
	m.Update(stale)
	if m.picker == nil || !m.picker.probing {
		t.Fatalf("stale result must not close the picker or end the new probe: picker=%v probing=%v", m.picker != nil, m.picker != nil && m.picker.probing)
	}

	// The second probe's own result opens the right video.
	media := uiMedia(dir)
	media.InputPath = filepath.Join(dir, "A_clip.MKV")
	media.FileName = "A_clip.MKV"
	m.Update(probeDoneMsg{path: media.InputPath, media: media})
	if m.picker != nil || m.state != stateSettings {
		t.Fatalf("real result should open settings: state=%v picker=%v", m.state, m.picker != nil)
	}
	if m.media.FileName != "A_clip.MKV" {
		t.Errorf("opened %q, want A_clip.MKV", m.media.FileName)
	}
}
