package main

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func uiCatalog() EncoderCatalog {
	return catalogFromAvailable(allTestEncoders())
}

func uiCatalogWithout(names ...string) EncoderCatalog {
	avail := allTestEncoders()
	for _, name := range names {
		delete(avail, name)
	}
	return catalogFromAvailable(avail)
}

func uiMedia(dir string) MediaInfo {
	return MediaInfo{
		InputPath:  filepath.Join(dir, "clip.mov"),
		FileName:   "clip.mov",
		SizeBytes:  10 * bytesPerMB,
		Duration:   60,
		Width:      1920,
		Height:     1080,
		FPS:        29.97,
		HasAudio:   true,
		VideoCodec: "h264",
		AudioCodec: "aac",
	}
}

func newUIModel(t *testing.T) (*model, string) {
	t.Helper()
	dir := t.TempDir()
	m := newModel(uiMedia(dir), uiCatalog())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	return m, dir
}

func sendKey(m *model, msg tea.KeyPressMsg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func pressRune(m *model, r rune) tea.Cmd {
	return sendKey(m, tea.KeyPressMsg{Code: r, Text: string(r)})
}

func pressText(m *model, s string) {
	for _, r := range s {
		pressRune(m, r)
	}
}

func pressSpecial(m *model, code rune) tea.Cmd {
	return sendKey(m, tea.KeyPressMsg{Code: code})
}

func pressEnter(m *model) tea.Cmd  { return pressSpecial(m, tea.KeyEnter) }
func pressEscape(m *model) tea.Cmd { return pressSpecial(m, tea.KeyEscape) }
func pressUp(m *model) tea.Cmd     { return pressSpecial(m, tea.KeyUp) }
func pressDown(m *model) tea.Cmd   { return pressSpecial(m, tea.KeyDown) }
func pressLeft(m *model) tea.Cmd   { return pressSpecial(m, tea.KeyLeft) }
func pressRight(m *model) tea.Cmd  { return pressSpecial(m, tea.KeyRight) }

func pressCtrl(m *model, r rune) tea.Cmd {
	return sendKey(m, tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl})
}

// pressRepeat sends a special key (an arrow or paging key) n times.
func pressRepeat(m *model, code rune, n int) {
	for i := 0; i < n; i++ {
		pressSpecial(m, code)
	}
}

func plainView(m *model) string {
	return ansi.Strip(m.View().Content)
}

func assertScreenShape(t *testing.T, m *model, w, h int) string {
	t.Helper()
	content := m.View().Content
	lines := strings.Split(content, "\n")
	if len(lines) != h {
		t.Errorf("screen has %d lines, want %d", len(lines), h)
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got != w {
			t.Errorf("line %d has width %d, want %d: %q", i, got, w, ansi.Strip(line))
		}
	}
	return ansi.Strip(content)
}

func TestViewModelBasicsAndLayout(t *testing.T) {
	m, _ := newUIModel(t)
	v := m.View()
	if !v.AltScreen {
		t.Error("View().AltScreen must be true")
	}
	if v.BackgroundColor == nil {
		t.Error("View().BackgroundColor should be set")
	}
	if !strings.Contains(v.WindowTitle, "clip.mov") {
		t.Errorf("WindowTitle = %q", v.WindowTitle)
	}

	sizes := [][2]int{{64, 20}, {72, 22}, {80, 24}, {100, 32}, {140, 40}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		plain := assertScreenShape(t, m, w, h)
		lines := strings.Split(plain, "\n")
		footer := lines[len(lines)-1]
		wantHints := "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home"
		if !strings.Contains(footer, wantHints) {
			t.Errorf("%dx%d footer missing hints:\n%s", w, h, footer)
		}
		for _, want := range []string{"T-encode", "clip.mov", "10.00 MB", "00:01:00", "1920×1080", "29.97 fps", "audio aac", "Format", "mp4", "Encoder", "libx264 (CPU · H.264)", "Goal Size (MB)", "blank = CRF", "Scale", "original", "Audio Bitrate", "128k", "2-Pass", "Output Path", "clip_tencoded.mp4", "Start Encode", "CRF 23 quality"} {
			if !strings.Contains(plain, want) {
				t.Errorf("%dx%d view missing %q", w, h, want)
			}
		}
		// Source metadata must remain intact at the minimum supported width.
		if w == minTermWidth && !strings.Contains(plain, "audio aac") {
			t.Errorf("%dx%d view cut off metadata:\n%s", w, h, strings.Join(lines[:5], "\n"))
		}
	}

	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	plain := assertScreenShape(t, m, 50, 12)
	if !strings.Contains(plain, "Terminal too small") {
		t.Errorf("small terminal should show resize message:\n%s", plain)
	}
}

func TestFormatAndEncoderCycles(t *testing.T) {
	m, _ := newUIModel(t)
	if m.format != "mp4" || m.encoder != "libx264" || m.focus != rowFormat {
		t.Fatalf("initial state wrong: %s %s focus=%d", m.format, m.encoder, m.focus)
	}
	if !strings.HasSuffix(m.outputInput.Value(), "clip_tencoded.mp4") {
		t.Errorf("default output = %q", m.outputInput.Value())
	}

	// mp4 -> mkv keeps libx264 and changes the default extension.
	pressRight(m)
	if m.format != "mkv" || m.encoder != "libx264" || !strings.HasSuffix(m.outputInput.Value(), "clip_tencoded.mkv") {
		t.Errorf("after mp4->mkv: format=%s enc=%s out=%s", m.format, m.encoder, m.outputInput.Value())
	}
	// mkv -> webm auto-selects VP9 and .webm.
	pressRight(m)
	if m.format != "webm" || m.encoder != "libvpx-vp9" || !strings.HasSuffix(m.outputInput.Value(), "clip_tencoded.webm") {
		t.Errorf("after mkv->webm: format=%s enc=%s out=%s", m.format, m.encoder, m.outputInput.Value())
	}
	// webm -> mp4 auto-selects libx264 again.
	pressRight(m)
	if m.format != "mp4" || m.encoder != "libx264" || !strings.HasSuffix(m.outputInput.Value(), "clip_tencoded.mp4") {
		t.Errorf("after webm->mp4: format=%s enc=%s out=%s", m.format, m.encoder, m.outputInput.Value())
	}
	// Left cycles backwards (mp4 -> webm).
	pressLeft(m)
	if m.format != "webm" || m.encoder != "libvpx-vp9" {
		t.Errorf("after Left: format=%s enc=%s", m.format, m.encoder)
	}

	// Encoder cycling in webm only offers VP9.
	pressDown(m)
	if m.focus != rowEncoder {
		t.Fatalf("focus = %d, want encoder", m.focus)
	}
	pressRight(m)
	if m.encoder != "libvpx-vp9" {
		t.Errorf("webm should keep libvpx-vp9, got %s", m.encoder)
	}

	// Going back to mp4 cannot keep VP9, so libx264 is selected automatically.
	pressUp(m) // encoder -> format
	if m.focus != rowFormat {
		t.Fatalf("focus = %d, want format", m.focus)
	}
	pressRight(m) // webm -> mp4
	if m.format != "mp4" || m.encoder != "libx264" {
		t.Fatalf("webm->mp4: format=%s enc=%s", m.format, m.encoder)
	}
	// mp4 -> mkv keeps libx264.
	pressRight(m)
	if m.format != "mkv" || m.encoder != "libx264" {
		t.Fatalf("mp4->mkv: format=%s enc=%s", m.format, m.encoder)
	}
	// All available encoders are selectable on mkv, in catalog order.
	pressDown(m)
	if m.focus != rowEncoder {
		t.Fatalf("focus = %d, want encoder", m.focus)
	}
	seen := []string{m.encoder}
	for i := 0; i < len(knownEncoders)-1; i++ {
		pressRight(m)
		seen = append(seen, m.encoder)
	}
	wantOrder := []string{"libx264", "libx265", "h264_nvenc", "hevc_nvenc", "h264_amf", "h264_qsv", "h264_videotoolbox", "libvpx-vp9"}
	if strings.Join(seen, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("mkv encoder cycle = %v, want %v", seen, wantOrder)
	}
	if m.encoder != "libvpx-vp9" {
		t.Errorf("cycle should end at libvpx-vp9, got %s", m.encoder)
	}
	// One more Right wraps to libx264.
	pressRight(m)
	if m.encoder != "libx264" {
		t.Errorf("cycle wrap = %s, want libx264", m.encoder)
	}
	// A webm format cannot keep libx264.
	pressUp(m)
	pressLeft(m) // mkv -> mp4
	if m.format != "mp4" || m.encoder != "libx264" {
		t.Fatalf("mkv + Left: format=%s enc=%s", m.format, m.encoder)
	}
	pressLeft(m) // mp4 -> webm
	if m.format != "webm" || m.encoder != "libvpx-vp9" {
		t.Errorf("mp4 + Left: format=%s enc=%s", m.format, m.encoder)
	}

}

func TestGoalEditingPreviewTwoPassAndWarnings(t *testing.T) {
	m, _ := newUIModel(t)
	pressRepeat(m, tea.KeyDown, 2)
	if m.focus != rowGoal {
		t.Fatalf("focus = %d, want goal", m.focus)
	}
	pressEnter(m)
	if !m.editing || m.editRow != rowGoal {
		t.Fatal("Enter on Goal Size should start editing")
	}
	plain := plainView(m)
	if !strings.Contains(plain, "EDITING") || !strings.Contains(plain, "[enter] save") {
		t.Errorf("editing mode/footer missing:\n%s", plain)
	}
	if strings.Contains(plain, "[↑/↓] move") {
		t.Error("normal-mode hints should be replaced while editing")
	}

	// Invalid text shows a live error and cannot be committed.
	pressText(m, "abc")
	if m.goalInput.Err == nil {
		t.Fatal("non-numeric Goal Size should set a validation error")
	}
	if plain := plainView(m); !strings.Contains(plain, "Goal Size must be a number") {
		t.Errorf("live validation error not shown:\n%s", plain)
	}
	pressEnter(m)
	if !m.editing {
		t.Error("invalid Goal Size must keep edit mode open")
	}
	if msg := plainView(m); strings.Count(msg, "Goal Size must be a number") != 1 {
		t.Errorf("validation error should not be duplicated:\n%s", msg)
	}

	// Esc restores the previous value (blank).
	pressEscape(m)
	if m.editing || m.goalInput.Value() != "" {
		t.Errorf("Esc should cancel editing: editing=%v value=%q", m.editing, m.goalInput.Value())
	}
	if plain := plainView(m); strings.Contains(plain, "Goal Size must be a number") {
		t.Error("error should clear after cancel")
	}

	// Enter "18": the live plan preview updates before committing.
	pressEnter(m)
	pressText(m, "18")
	if plain := plainView(m); !strings.Contains(plain, "video 2213 kbps") {
		t.Errorf("live plan preview missing 2213 kbps:\n%s", plain)
	}
	pressEnter(m)
	if m.editing || m.goalInput.Value() != "18" {
		t.Fatalf("commit failed: editing=%v value=%q", m.editing, m.goalInput.Value())
	}
	plain = plainView(m)
	if !strings.Contains(plain, "video 2213 kbps · audio 128k · 5% safety margin") {
		t.Errorf("goal plan summary wrong:\n%s", plain)
	}
	if strings.Contains(plain, "2-pass") {
		t.Errorf("2-pass should be off initially:\n%s", plain)
	}
	if !m.twoPassApplicable() {
		t.Error("two-pass should be applicable for goal + libx264")
	}

	// Turn 2-Pass on: plan summary includes it.
	pressRepeat(m, tea.KeyDown, 3)
	if m.focus != rowTwoPass {
		t.Fatalf("focus = %d, want two-pass", m.focus)
	}
	pressRight(m)
	if !m.twoPass {
		t.Fatal("Right should toggle 2-Pass on")
	}
	if plain := plainView(m); !strings.Contains(plain, "video 2213 kbps · audio 128k · 2-pass · 5% safety margin") {
		t.Errorf("2-pass plan summary missing:\n%s", plain)
	}

	// libx265 still supports two-pass.
	pressRepeat(m, tea.KeyUp, 4)
	if m.focus != rowEncoder {
		t.Fatalf("focus = %d, want encoder", m.focus)
	}
	pressRight(m)
	if m.encoder != "libx265" {
		t.Fatalf("encoder = %s, want libx265", m.encoder)
	}
	plan, err := MakePlan(m.previewConfig(18), m.catalog.Available)
	if err != nil || !plan.UseTwoPass {
		t.Errorf("x265 should use two-pass: plan=%+v err=%v", plan.UseTwoPass, err)
	}

	// A GPU encoder makes 2-Pass inactive even though the toggle is still on.
	pressRight(m)
	if m.encoder != "h264_nvenc" {
		t.Fatalf("encoder = %s, want h264_nvenc", m.encoder)
	}
	plain = plainView(m)
	if !strings.Contains(plain, "inactive · needs Goal + libx264/x265") {
		t.Errorf("inactive hint missing for GPU encoder:\n%s", plain)
	}
	if strings.Contains(plain, "2-pass") {
		t.Errorf("inactive 2-pass must not appear in the plan summary:\n%s", plain)
	}
	plan, err = MakePlan(m.previewConfig(18), m.catalog.Available)
	if err != nil || plan.UseTwoPass || plan.Passes != 1 {
		t.Errorf("GPU encoder must force single pass: use=%v passes=%d err=%v", plan.UseTwoPass, plan.Passes, err)
	}
	if !m.twoPass {
		t.Error("toggle state should remain stored while inactive")
	}

	// Clearing Goal Size switches to CRF mode and leaves two-pass inactive.
	pressRepeat(m, tea.KeyDown, 1) // encoder -> goal
	pressEnter(m)
	pressCtrl(m, 'u')
	pressEnter(m)
	if m.editing || m.goalInput.Value() != "" {
		t.Fatalf("clearing goal failed: editing=%v value=%q", m.editing, m.goalInput.Value())
	}
	plain = plainView(m)
	if !strings.Contains(plain, "CRF 23 quality") && !strings.Contains(plain, qualityModeLabel(m.encoder)+" quality") {
		t.Errorf("CRF plan summary missing:\n%s", plain)
	}
	if strings.Contains(plain, "video ") {
		t.Errorf("CRF plan should not mention a video bitrate:\n%s", plain)
	}
	plan, err = MakePlan(m.previewConfig(0), m.catalog.Available)
	if err != nil || plan.UseTwoPass || plan.Bitrate.HasGoal {
		t.Errorf("blank goal must not use two-pass: %+v err=%v", plan, err)
	}
}

func TestTinyGoalClampsAndWarns(t *testing.T) {
	m, _ := newUIModel(t)
	pressRepeat(m, tea.KeyDown, 2)
	pressEnter(m)
	pressText(m, "0.001")
	pressEnter(m)
	if m.editing {
		t.Fatal("0.001 should be a valid positive goal")
	}
	pressRepeat(m, tea.KeyDown, 3)

	pressRight(m) // two-pass on

	plain := plainView(m)
	for _, want := range []string{"video 50 kbps", "clamped to 50 kbps", "2-pass"} {
		if !strings.Contains(plain, want) {
			t.Errorf("tiny goal view missing %q:\n%s", want, plain)
		}
	}
	plan, err := m.prepareStartPlan()
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Bitrate.Clamped || plan.Bitrate.VideoKbps != 50 || plan.Bitrate.Warning == "" {
		t.Errorf("plan should be clamped with warning: %+v", plan.Bitrate)
	}
	if !plan.UseTwoPass {
		t.Error("clamped goal + CPU + toggle should still plan two passes")
	}
}

func TestOutputPathEditingAndFormatRebase(t *testing.T) {
	m, _ := newUIModel(t)
	pressRight(m) // mp4 -> mkv
	pressRepeat(m, tea.KeyDown, 6)
	if m.focus != rowOutput {
		t.Fatalf("focus = %d, want output", m.focus)
	}
	pressEnter(m)
	if !m.editing || m.editRow != rowOutput {
		t.Fatal("Enter on Output Path should start editing")
	}
	pressCtrl(m, 'u')
	pressText(m, "custom")
	pressEnter(m)
	if m.editing || m.outputInput.Value() != "custom.mkv" || m.autoOutput {
		t.Fatalf("custom output commit wrong: editing=%v value=%q auto=%v", m.editing, m.outputInput.Value(), m.autoOutput)
	}
	if !strings.Contains(m.status.text, "Output extension set to .mkv") {
		t.Errorf("expected extension notice, got %q", m.status.text)
	}

	// Typing a wrong extension normalizes to the selected format.
	pressEnter(m)
	pressCtrl(m, 'u')
	pressText(m, "final.mp4")
	pressEnter(m)
	if m.outputInput.Value() != "final.mkv" {
		t.Errorf("output = %q, want final.mkv", m.outputInput.Value())
	}
	if !strings.Contains(m.status.text, ".mkv") {
		t.Errorf("extension notice missing: %q", m.status.text)
	}

	// Custom output keeps its base name and swaps extension when Format changes.
	pressRepeat(m, tea.KeyUp, 6)
	pressRight(m) // mkv -> webm
	if m.format != "webm" || m.encoder != "libvpx-vp9" || m.outputInput.Value() != "final.webm" {
		t.Errorf("after webm: format=%s enc=%s out=%q", m.format, m.encoder, m.outputInput.Value())
	}
	if m.autoOutput {
		t.Error("custom output should stay custom after format change")
	}
	pressRight(m) // webm -> mp4
	if m.format != "mp4" || m.encoder != "libx264" || m.outputInput.Value() != "final.mp4" {
		t.Errorf("after mp4: format=%s enc=%s out=%q", m.format, m.encoder, m.outputInput.Value())
	}
	pressRight(m) // mp4 -> mkv
	if m.outputInput.Value() != "final.mkv" {
		t.Errorf("after mkv: out=%q", m.outputInput.Value())
	}

	// A bare name gets the format extension appended.
	pressRepeat(m, tea.KeyDown, 6)
	pressEnter(m)
	pressCtrl(m, 'u')
	pressText(m, "renamed")
	pressEnter(m)
	if m.outputInput.Value() != "renamed.mkv" {
		t.Errorf("bare name should gain extension, got %q", m.outputInput.Value())
	}
	m.clearStatus()

	// A directory-like path and an empty path are rejected without leaving edit mode.
	pressEnter(m)
	pressCtrl(m, 'u')
	pressText(m, "folder/")
	pressEnter(m)
	if !m.editing || m.status.kind != statusError || !strings.Contains(m.status.text, "file name") {
		t.Errorf("trailing slash should be rejected: editing=%v status=%+v", m.editing, m.status)
	}
	pressCtrl(m, 'u')
	pressEnter(m)
	if !m.editing || m.status.kind != statusError || !strings.Contains(m.status.text, "cannot be empty") {
		t.Errorf("empty output should be rejected: editing=%v status=%+v", m.editing, m.status)
	}
	pressEscape(m)
	if m.editing || m.outputInput.Value() != "renamed.mkv" {
		t.Errorf("Esc should restore output: editing=%v value=%q", m.editing, m.outputInput.Value())
	}
}

func TestOutputValidationAndOverwritePrompt(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(in, []byte("source"), 0o644); err != nil {
		t.Fatal(err)
	}
	media := uiMedia(dir)
	media.InputPath = in
	media.FileName = "clip.mp4"
	m := newModel(media, uiCatalog())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	out := autoOutputPath(in, "mp4")

	// Output equal to the input is rejected.
	m.outputInput.SetValue(in)
	cmd := m.requestStart()
	if cmd != nil || m.state != stateSettings || m.confirmOverwrite {
		t.Fatalf("output==input must not start: cmd=%v state=%v confirm=%v", cmd != nil, m.state, m.confirmOverwrite)
	}
	if m.status.kind != statusError || !strings.Contains(m.status.text, "different from the input file") {
		t.Errorf("expected same-path error, got %+v", m.status)
	}

	// Missing parent folder is rejected.
	m.clearStatus()
	m.outputInput.SetValue(filepath.Join(dir, "missing-folder", "out.mp4"))
	if cmd := m.requestStart(); cmd != nil || !strings.Contains(m.status.text, "output folder does not exist") {
		t.Errorf("expected missing-folder error, got status=%+v cmd=%v", m.status, cmd != nil)
	}

	// A directory as output is rejected.
	dirOut := filepath.Join(dir, "folder.mp4")
	if err := os.Mkdir(dirOut, 0o755); err != nil {
		t.Fatal(err)
	}
	m.clearStatus()
	m.outputInput.SetValue(dirOut)
	if cmd := m.requestStart(); cmd != nil || !strings.Contains(m.status.text, "folder") {
		t.Errorf("expected folder error, got status=%+v cmd=%v", m.status, cmd != nil)
	}

	// Existing file triggers the overwrite prompt instead of starting.
	m.outputInput.SetValue(out)
	if err := os.WriteFile(out, []byte("old output"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.focus = rowStart
	pressEnter(m)
	if !m.confirmOverwrite || m.state != stateSettings {
		t.Fatalf("existing output should open confirmation: confirm=%v state=%v status=%+v", m.confirmOverwrite, m.state, m.status)
	}
	if m.pendingPlan.Config.OutputPath != out {
		t.Errorf("pending plan output = %q, want %q", m.pendingPlan.Config.OutputPath, out)
	}
	plain := plainView(m)
	for _, want := range []string{"Overwrite existing file?", "already exists", "[y] overwrite", "[n/esc] cancel"} {
		if !strings.Contains(plain, want) {
			t.Errorf("confirm view missing %q:\n%s", want, plain)
		}
	}
	// n cancels and keeps the existing file.
	pressRune(m, 'n')
	if m.confirmOverwrite || m.state != stateSettings {
		t.Errorf("n should cancel confirmation: confirm=%v state=%v", m.confirmOverwrite, m.state)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("existing output should remain after cancel: %v", err)
	}
	if !strings.Contains(m.status.text, "Overwrite canceled") {
		t.Errorf("cancel status = %+v", m.status)
	}
	// Enter reopens, Esc cancels.
	pressEnter(m)
	if !m.confirmOverwrite {
		t.Fatal("Enter on Start Encode should ask again")
	}
	pressEscape(m)
	if m.confirmOverwrite {
		t.Error("Esc should cancel overwrite prompt")
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("existing output should remain after Esc: %v", err)
	}

	// Without an existing file, Enter starts the encode state and returns a command.
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	cmd = pressEnter(m)
	if cmd == nil || m.state != stateEncoding {
		t.Fatalf("Enter on Start Encode should begin encoding: cmd=%v state=%v status=%+v", cmd != nil, m.state, m.status)
	}
	if m.plan.Config.OutputPath != out || m.plan.Config.GoalMB != 0 {
		t.Errorf("started plan wrong: %+v", m.plan.Config)
	}
	// The command was not executed in this unit test, so finish the fake session cleanly.
	m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true}})
	if m.state != stateSettings {
		t.Errorf("canceled fake session should return to settings, got %v", m.state)
	}
}

func TestEncodingProgressCompletionAndFooterModes(t *testing.T) {
	m, dir := newUIModel(t)
	out := filepath.Join(dir, "clip_tencoded.mp4")
	m.outputInput.SetValue(out)
	m.goalInput.SetValue("18")
	m.twoPass = true

	plan, err := m.prepareStartPlan()
	if err != nil {
		t.Fatal(err)
	}
	cmd := m.beginEncode(plan)
	if cmd == nil || m.state != stateEncoding || !m.plan.UseTwoPass {
		t.Fatalf("beginEncode failed: cmd=%v state=%v twoPass=%v", cmd != nil, m.state, m.plan.UseTwoPass)
	}
	m.encodeStarted = time.Now().Add(-4 * time.Second)

	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"ENCODING", "Pass 1 of 2", "libx264 · mp4 · scale original · audio 128k · 2-pass", "Output", "Speed --", "ETA --:--:--", "[c] cancel  [ctrl+c] cancel & quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("initial encoding view missing %q:\n%s", want, plain)
		}
	}

	// Pass 1 progress: 30 s of 60 s, 4x speed -> 17.5% overall.
	_, waitCmd := m.Update(encodeProgressMsg{progress: EncodeProgress{
		Pass: 1, Passes: 2, OutTime: 30, Duration: 60, Speed: 4, Fraction: 0.175,
	}})
	if waitCmd == nil {
		t.Fatal("progress should schedule the next event wait")
	}
	if m.percent != 0.175 || m.speed != 4 || !m.hasETA {
		t.Errorf("pass 1 state wrong: percent=%v speed=%v hasETA=%v", m.percent, m.speed, m.hasETA)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"Pass 1 of 2", "4.0x", "Speed 4.0x", "Elapsed 00:00:04", "ETA 00:00:35", "18%", "pass 1/2"} {
		if !strings.Contains(plain, want) {
			t.Errorf("pass 1 view missing %q:\n%s", want, plain)
		}
	}

	// Pass 2 progress: half of pass 2 -> 35% + 0.65*0.5 = 67.5%.
	_, waitCmd = m.Update(encodeProgressMsg{progress: EncodeProgress{
		Pass: 2, Passes: 2, OutTime: 30, Duration: 60, Speed: 2, Fraction: 0.675,
	}})
	if waitCmd == nil {
		t.Fatal("pass 2 progress should schedule the next event wait")
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"Pass 2 of 2", "2.0x", "ETA 00:00:15", "68%", "pass 2/2"} {
		if !strings.Contains(plain, want) {
			t.Errorf("pass 2 view missing %q:\n%s", want, plain)
		}
	}

	// Finish: 4 MB output under an 18 MB goal, saving 60% vs the 10 MB source.
	// Use a short relative path here so the whole path fits on one completion line.
	shortOut := "clip_tencoded.mp4"
	_, doneCmd := m.Update(encodeDoneMsg{result: EncodeResult{
		Success: true, OutputPath: shortOut, OutputSize: 4 * bytesPerMB, Elapsed: 12 * time.Second,
	}})
	if doneCmd != nil {
		t.Errorf("completion should not schedule another wait, got %v", doneCmd)
	}
	if m.state != stateComplete || m.percent != 1 {
		t.Fatalf("state = %v percent = %v, want complete/1", m.state, m.percent)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"COMPLETE", "Encoding finished", "00:00:12",
		shortOut, "4.00 MB", "18.00 MB goal · under by 14.00 MB",
		"60.0% vs original (10.00 MB → 4.00 MB)", "Encode time", "00:00:12",
		"[r] settings  [q] quit  [esc] home", "● COMPLETE",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("completion view missing %q:\n%s", want, plain)
		}
	}

	// r returns to settings.
	if cmd := pressRune(m, 'r'); cmd != nil {
		t.Errorf("r should not quit, got cmd %v", cmd)
	}
	if m.state != stateSettings {
		t.Fatalf("r should return to settings, got %v", m.state)
	}
	plain = assertScreenShape(t, m, 100, 32)
	if !strings.Contains(plain, "● READY") || !strings.Contains(plain, "PLAN") {
		t.Errorf("settings did not come back:\n%s", plain)
	}
	// q requests quit.
	if cmd := pressRune(m, 'q'); cmd == nil {
		t.Error("q on settings should return tea.Quit")
	}
}

func TestCompletionVariants(t *testing.T) {
	m, _ := newUIModel(t)
	outLong := `C:\Users\someone\Videos\Projects\Recordings\2026\December\HolidayTrip\Exports\FinalVersion\clip_tencoded.mp4`

	// Over target and larger than the source.
	m.state = stateComplete
	m.plan = EncodePlan{Config: EncodeConfig{GoalMB: 10, Format: "mp4", InputPath: m.media.InputPath, OutputPath: "out.mp4"}}
	m.result = EncodeResult{Success: true, OutputPath: "out.mp4", OutputSize: 12 * bytesPerMB, Elapsed: 5 * time.Second}
	plain := plainView(m)
	for _, want := range []string{"over by 2.00 MB", "-20.0% vs original", "2.00 MB larger"} {
		if !strings.Contains(plain, want) {
			t.Errorf("over-target completion missing %q:\n%s", want, plain)
		}
	}

	// A long output path wraps instead of hiding its middle.
	m2, _ := newUIModel(t)
	m2.state = stateComplete
	m2.plan = EncodePlan{Config: EncodeConfig{InputPath: m2.media.InputPath, OutputPath: outLong, GoalMB: 18}}
	m2.result = EncodeResult{Success: true, OutputPath: outLong, OutputSize: 4 * bytesPerMB, Elapsed: time.Second}
	longPlain := assertScreenShape(t, m2, 100, 32)
	if !strings.Contains(longPlain, outLong[:60]) || !strings.Contains(longPlain, "clip_tencoded.mp4") {
		t.Errorf("long output path should be wrapped, not truncated:\n%s", longPlain)
	}

	// CRF mode has no target size.
	m.plan.Config.GoalMB = 0
	m.result.OutputSize = 5 * bytesPerMB
	plain = plainView(m)
	for _, want := range []string{"not set · quality (CRF) mode", "50.0% vs original"} {
		if !strings.Contains(plain, want) {
			t.Errorf("CRF completion missing %q:\n%s", want, plain)
		}
	}

	// Exactly on target.
	m.plan.Config.GoalMB = 5
	m.result.OutputSize = 5 * bytesPerMB
	plain = plainView(m)
	if !strings.Contains(plain, "5.00 MB goal · on target") {
		t.Errorf("on-target completion missing:\n%s", plain)
	}

	// q quits from completion.
	if cmd := pressRune(m, 'q'); cmd == nil {
		t.Error("q on completion should return tea.Quit")
	}
}

func TestCancelFlows(t *testing.T) {
	setupEncoding := func(t *testing.T, m *model) (context.CancelFunc, context.Context) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		m.state = stateEncoding
		m.events = make(chan tea.Msg, 8)
		m.encodeCancel = cancel
		m.encodeDone = make(chan struct{})
		m.encodeStarted = time.Now()
		m.plan = EncodePlan{
			Config:  EncodeConfig{InputPath: m.media.InputPath, OutputPath: "out.mp4", Format: "mp4", Encoder: "libx264", GoalMB: 18, Scale: "original", AudioBitrate: "128k", Duration: 60, HasAudio: true},
			Passes:  2,
			Weights: []float64{0.35, 0.65},
		}
		m.encodingPasses = 2
		m.encodingPass = 1
		return cancel, ctx
	}

	t.Run("c cancels and returns to settings", func(t *testing.T) {
		m, _ := newUIModel(t)
		cancel, ctx := setupEncoding(t, m)
		defer cancel()
		if cmd := pressRune(m, 'c'); cmd != nil {
			t.Error("c should wait for ffmpeg to stop, not quit immediately")
		}
		if m.state != stateCanceling {
			t.Fatalf("state = %v, want canceling", m.state)
		}
		if ctx.Err() == nil {
			t.Error("cancel func was not called")
		}
		plain := plainView(m)
		for _, want := range []string{"CANCELING", "stopping ffmpeg", "CANCEL", "waiting for ffmpeg to stop"} {
			if !strings.Contains(plain, want) {
				t.Errorf("canceling view missing %q:\n%s", want, plain)
			}
		}
		// Unrelated keys are ignored while stopping.
		pressRune(m, 'x')
		if m.state != stateCanceling {
			t.Error("state changed on unrelated key while canceling")
		}
		_, cmd := m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true}})
		if cmd != nil {
			t.Error("c-cancel should return to settings, not quit")
		}
		if m.state != stateSettings {
			t.Fatalf("state = %v, want settings", m.state)
		}
		if m.status.kind != statusInfo || !strings.Contains(m.status.text, "Encoding canceled") {
			t.Errorf("cancel status = %+v", m.status)
		}
		plain = plainView(m)
		if !strings.Contains(plain, "Encoding canceled. Partial output was removed.") || !strings.Contains(plain, "● READY") {
			t.Errorf("settings view after cancel missing status:\n%s", plain)
		}
	})

	t.Run("cleanup failure is reported", func(t *testing.T) {
		m, _ := newUIModel(t)
		cancel, _ := setupEncoding(t, m)
		defer cancel()
		pressRune(m, 'c')
		m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true, CleanupErr: errors.New("file is locked")}})
		if m.state != stateSettings {
			t.Fatalf("state = %v, want settings", m.state)
		}
		if m.status.kind != statusError || !strings.Contains(m.status.text, "could not be removed") || !strings.Contains(m.status.text, "file is locked") {
			t.Errorf("cleanup failure status = %+v", m.status)
		}
		plain := plainView(m)
		if !strings.Contains(plain, "partial output could not be removed: file is locked") {
			t.Errorf("settings view should report the cleanup failure:\n%s", plain)
		}
		if strings.Contains(plain, "Partial output was removed.") {
			t.Errorf("settings view must not claim the partial output was removed:\n%s", plain)
		}
	})

	t.Run("ctrl+c cancels and quits", func(t *testing.T) {
		m, _ := newUIModel(t)
		cancel, ctx := setupEncoding(t, m)
		defer cancel()
		pressCtrl(m, 'c')
		if m.state != stateCanceling || !m.cancelQuit {
			t.Fatalf("ctrl+c should cancel and remember to quit: state=%v quit=%v", m.state, m.cancelQuit)
		}
		if ctx.Err() == nil {
			t.Error("cancel func was not called by ctrl+c")
		}
		_, cmd := m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true}})
		if cmd == nil {
			t.Error("ctrl+c cancel should request quit once ffmpeg stops")
		}
	})

	t.Run("success wins if cancel arrives after ffmpeg finished", func(t *testing.T) {
		m, _ := newUIModel(t)
		cancel, _ := setupEncoding(t, m)
		defer cancel()
		pressRune(m, 'c')
		m.Update(encodeDoneMsg{result: EncodeResult{Success: true, OutputPath: "out.mp4", OutputSize: 100, Elapsed: time.Second}})
		if m.state != stateComplete {
			t.Errorf("successful result should win, got state %v", m.state)
		}
	})
}

func TestFailureViewAndMissingEncoderView(t *testing.T) {
	t.Run("failure view", func(t *testing.T) {
		m, _ := newUIModel(t)
		m.state = stateFailed
		m.plan = EncodePlan{Config: EncodeConfig{InputPath: m.media.InputPath, OutputPath: "out.mp4", GoalMB: 18}}
		m.result = EncodeResult{
			Err:    errors.New("ffmpeg failed on pass 2 of 2"),
			Detail: "Error opening output file out.mp4\nNo such file or directory",
		}
		plain := assertScreenShape(t, m, 100, 32)
		for _, want := range []string{"FAILED", "Encode failed", "ffmpeg failed on pass 2 of 2", "ffmpeg output", "Error opening output file out.mp4", "No such file or directory", "Any partial output file was removed", "[r] settings  [q] quit", "● FAILED"} {
			if !strings.Contains(plain, want) {
				t.Errorf("failure view missing %q:\n%s", want, plain)
			}
		}
		// A failed partial-output cleanup must be reported, not hidden.
		m.result.CleanupErr = errors.New("file is locked")
		plain = assertScreenShape(t, m, 100, 32)
		for _, want := range []string{"The partial output could not be removed: file is locked", "Your source file is unchanged"} {
			if !strings.Contains(plain, want) {
				t.Errorf("failure cleanup view missing %q:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "Any partial output file was removed") {
			t.Errorf("failure cleanup view must not claim removal:\n%s", plain)
		}
		if cmd := pressRune(m, 'r'); cmd != nil || m.state != stateSettings {
			t.Errorf("r from failure should return to settings: state=%v cmd=%v", m.state, cmd != nil)
		}
		m.state = stateFailed
		if cmd := pressRune(m, 'q'); cmd == nil {
			t.Error("q from failure should quit")
		}
	})

	t.Run("webm without vp9", func(t *testing.T) {
		dir := t.TempDir()
		m := newModel(uiMedia(dir), uiCatalogWithout("libvpx-vp9"))
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
		pressUp(m) // wrap up to rowStart
		pressUp(m) // rowOutput
		pressUp(m) // rowTwoPass
		pressUp(m) // rowAudio
		pressUp(m) // rowScale
		pressUp(m) // rowGoal
		pressUp(m) // rowEncoder
		pressUp(m) // rowFormat
		if m.focus != rowFormat {
			t.Fatalf("focus = %d, want format", m.focus)
		}
		pressLeft(m) // mp4 -> webm
		if m.format != "webm" || m.encoder != "" {
			t.Fatalf("format=%s encoder=%q, want webm with no encoder", m.format, m.encoder)
		}
		plain := plainView(m)
		if !strings.Contains(plain, "no encoder for .webm") {
			t.Errorf("encoder row should explain missing encoder:\n%s", plain)
		}
		if !strings.Contains(plain, "WebM needs libvpx-vp9") {
			t.Errorf("plan info should explain missing WebM encoder:\n%s", plain)
		}
		if cmd := m.requestStart(); cmd != nil || m.state != stateSettings {
			t.Errorf("cannot start webm without VP9: state=%v cmd=%v", m.state, cmd != nil)
		}
		if m.confirmOverwrite || m.status.kind != statusError || !strings.Contains(m.status.text, "WebM needs libvpx-vp9") {
			t.Errorf("start should fail with WebM message, status=%+v", m.status)
		}
		pressDown(m)
		// Output should already end in .webm even with no encoder.
		if !strings.HasSuffix(m.outputInput.Value(), "clip_tencoded.webm") {
			t.Errorf("auto output for webm = %q", m.outputInput.Value())
		}
	})

	t.Run("no audio source", func(t *testing.T) {
		dir := t.TempDir()
		media := uiMedia(dir)
		media.HasAudio = false
		media.AudioCodec = ""
		m := newModel(media, uiCatalog())
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
		plain := plainView(m)
		for _, want := range []string{"no audio", "no audio track", "CRF 23 quality · libx264 · no audio"} {
			if !strings.Contains(plain, want) {
				t.Errorf("no-audio view missing %q:\n%s", want, plain)
			}
		}
		if plan, err := MakePlan(m.previewConfig(0), m.catalog.Available); err != nil || plan.AudioCodec != "" {
			t.Errorf("no-audio plan should have no audio codec: %+v err=%v", plan, err)
		}
	})
}

func TestEditingHelpAndKeyTyping(t *testing.T) {
	m, _ := newUIModel(t)
	// Editing Goal takes typed digits as text, not as shortcuts.
	pressRepeat(m, tea.KeyDown, 2)
	pressEnter(m)
	pressText(m, "0.12345678")
	if got := m.goalInput.Value(); got != "0.12345678" {
		t.Errorf("typing digits failed: %q", got)
	}
	// CharLimit is 10, so another digit is ignored.
	pressRune(m, '9')
	if got := m.goalInput.Value(); got != "0.12345678" {
		t.Errorf("CharLimit not enforced: %q", got)
	}
	// Backspace edits text.
	pressSpecial(m, tea.KeyBackspace)
	if got := m.goalInput.Value(); got != "0.1234567" {
		t.Errorf("backspace failed: %q", got)
	}
	// Enter commits a valid value; arrow keys navigate again instead of typing.
	pressEnter(m)
	if m.goalInput.Value() != "0.1234567" || m.editing {
		t.Errorf("commit failed: %q editing=%v err=%v", m.goalInput.Value(), m.editing, m.goalInput.Err)
	}
	if m.focus != rowGoal {
		t.Errorf("focus should stay on Goal Size, got %d", m.focus)
	}
	// Letter keys are not shortcuts: j/k/h/l do nothing outside edit mode.
	for _, r := range []rune{'k', 'j', 'h', 'l'} {
		if cmd := pressRune(m, r); cmd != nil || m.focus != rowGoal {
			t.Errorf("%q should not navigate: focus=%d cmd=%v", r, m.focus, cmd != nil)
		}
	}
	if cmd := pressUp(m); cmd != nil || m.focus != rowEncoder {
		t.Errorf("up arrow should move to Encoder: focus=%d cmd=%v", m.focus, cmd != nil)
	}
	// ctrl+c quits from editing.
	pressDown(m) // back to goal
	pressEnter(m)
	if cmd := pressCtrl(m, 'c'); cmd == nil {
		t.Error("ctrl+c should quit even while editing")
	}
}

func TestAutoOutputPathHelpers(t *testing.T) {
	// The helper uses the input folder, base name, and the selected format.
	in := filepath.Join("some", "dir", "my.video.mov")
	got := autoOutputPath(in, "mp4")
	want := filepath.Join("some", "dir", "my.video_tencoded.mp4")
	if got != want {
		t.Errorf("autoOutputPath = %q, want %q", got, want)
	}
	if got := autoOutputPath(filepath.Join("dir", ".hidden"), "mkv"); got != filepath.Join("dir", "video_tencoded.mkv") {
		t.Errorf("dotfile default = %q", got)
	}
	cases := []struct{ in, format, want string }{
		{"out", "mp4", "out.mp4"},
		{"out.mkv", "mp4", "out.mp4"},
		{"out.WEBM", "mkv", "out.mkv"},
		{"final.v2", "webm", "final.v2.webm"},
	}
	for _, tc := range cases {
		if got := normalizeOutputExt(tc.in, tc.format); got != tc.want {
			t.Errorf("normalizeOutputExt(%q,%q) = %q, want %q", tc.in, tc.format, got, tc.want)
		}
	}
}

func TestDashboardLayout(t *testing.T) {
	m, _ := newUIModel(t) // 100x32

	plain := assertScreenShape(t, m, 100, 32)
	lines := strings.Split(plain, "\n")

	// Slim header on top, key hints at the bottom; no extra editor chrome.
	if !strings.Contains(lines[0], "T-encode · ▶ encode") || !strings.Contains(lines[0], "● READY") || !strings.Contains(lines[0], " 1/8 ") {
		t.Errorf("header missing section, position, or state badge: %q", lines[0])
	}
	if !strings.Contains(lines[31], "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home  [q] quit") {
		t.Errorf("hint bar wrong: %q", lines[31])
	}
	if strings.Contains(plain, "NORMAL") || strings.Contains(plain, "INSERT") {
		t.Errorf("view should not show editor modes:\n%s", plain)
	}
	for i, line := range lines[1:31] {
		if strings.HasPrefix(line, "~") {
			t.Errorf("body row %d should not have a tilde: %q", i+1, line)
		}
	}

	// The float is centered horizontally: block width 88 on a 100 column screen
	// leaves 6 columns on each side.
	panelTop := -1
	for i, line := range lines {
		if strings.Contains(line, "╭─ Settings ") {
			panelTop = i
		}
	}
	if panelTop < 0 {
		t.Fatalf("settings float not found:\n%s", plain)
	}
	if got := strings.Index(lines[panelTop], "╭─ Settings "); got != 6 {
		t.Errorf("float starts at column %d, want 6 (centered):\n%s", got, lines[panelTop])
	}

	// The dashboard is centered vertically inside the body area (rows 1..30).
	body := lines[1:31]
	first, last := -1, -1
	for i, line := range body {
		if strings.TrimSpace(line) != "" {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 1 {
		t.Errorf("dashboard should have a top margin, first content row = %d", first)
	}
	topMargin := first
	bottomMargin := len(body) - 1 - last
	if diff := topMargin - bottomMargin; diff < -1 || diff > 1 {
		t.Errorf("dashboard is not vertically centered: top=%d bottom=%d", topMargin, bottomMargin)
	}

	// The gradient wordmark and file info show on tall screens.
	if !strings.Contains(plain, "█████") {
		t.Error("tall screen should show the dashboard wordmark")
	}
	if !strings.Contains(plain, "clip.mov") || !strings.Contains(plain, "10.00 MB · 00:01:00 · 1920×1080") {
		t.Errorf("dashboard header missing file info:\n%s", plain)
	}

	// At 64x20 the wordmark is hidden; the panel, plan, and hints remain.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	smallPlain := assertScreenShape(t, m, 64, 20)
	smallLines := strings.Split(smallPlain, "\n")
	for _, want := range []string{"clip.mov", "10.00 MB", "╭─ Settings ", "CRF 23 quality", "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home"} {
		if !strings.Contains(smallPlain, want) {
			t.Errorf("64x20 dashboard missing %q:\n%s", want, smallPlain)
		}
	}
	if strings.Contains(smallPlain, "██") {
		t.Errorf("64x20 should not show the wordmark:\n%s", smallPlain)
	}
	foundSmall := false
	for _, line := range smallLines {
		if strings.HasPrefix(line, "  ╭─ Settings ") {
			foundSmall = true
			break
		}
	}
	if !foundSmall {
		t.Errorf("64x20 float not found at centered offset:\n%s", smallPlain)
	}

	// The focused row has the bar prefix; other rows are indented by two cells.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	plain = plainView(m)
	for _, row := range []string{"│▌ Format", "│  Encoder", "│  Goal Size (MB)", "│  Scale", "│  Audio Bitrate", "│  2-Pass", "│  Output Path", "│  ▸ Start Encode"} {
		if !strings.Contains(plain, row) {
			t.Errorf("focus prefix missing %q:\n%s", row, plain)
		}
	}
	pressDown(m) // focus moves to Encoder (row 2)
	plain = plainView(m)
	for _, row := range []string{"│  Format", "│▌ Encoder", "│  Goal Size (MB)", "│  Scale", "│  Audio Bitrate", "│  2-Pass", "│  Output Path", "│  ▸ Start Encode"} {
		if !strings.Contains(plain, row) {
			t.Errorf("focus prefix after moving down missing %q:\n%s", row, plain)
		}
	}
	if !strings.Contains(plain, " 2/8 ") {
		t.Errorf("header should show the new row position:\n%s", plain)
	}

	// Encoding keeps the dashboard centered and adds the mode to the statusline.
	m.twoPass = true
	m.goalInput.SetValue("18")
	plan, err := m.prepareStartPlan()
	if err != nil {
		t.Fatal(err)
	}
	m.beginEncode(plan)
	encPlain := assertScreenShape(t, m, 100, 32)
	encLines := strings.Split(encPlain, "\n")
	if !strings.Contains(encLines[0], "T-encode · ▶ encoding") || !strings.Contains(encLines[0], "● ENCODING") || !strings.Contains(encLines[0], " pass 1/2 ") {
		t.Errorf("encoding header wrong: %q", encLines[0])
	}
	if !strings.Contains(encPlain, "╭─ Encoding ") {
		t.Errorf("encoding float missing:\n%s", encPlain)
	}
	m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true}})
	if m.state != stateSettings {
		t.Fatalf("cleanup returned to state %v, want settings", m.state)
	}
}

func TestDashboardFitsSmallScreens(t *testing.T) {
	t.Run("64x20 keeps warning and status over the plan", func(t *testing.T) {
		m, _ := newUIModel(t)
		m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
		m.goalInput.SetValue("0.001")
		m.setStatus(statusNotice, "Overwrite canceled. Choose another Output Path, or press Enter on Start Encode to confirm again.")

		plain := assertScreenShape(t, m, 64, 20)
		for _, want := range []string{
			"╭─ Settings ",
			"Goal size cannot cover the audio track. Video bitrate",
			"clamped to 50 kbps; the output will likely exceed the", "goal.",
			"Overwrite canceled.", "Enter on Start Encode to confirm again.",
			"[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home",
		} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x20 view missing %q:\n%s", want, plain)
			}
		}
		// The plan is the lowest priority and is dropped to make room.
		if strings.Contains(plain, "PLAN ") {
			t.Errorf("plan should yield to the warning and status:\n%s", plain)
		}
	})

	t.Run("80x26 keeps the wordmark and all notes", func(t *testing.T) {
		m, _ := newUIModel(t)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 26})
		m.goalInput.SetValue("0.001")
		m.setStatus(statusNotice, "Overwrite canceled. Choose another Output Path, or press Enter on Start Encode to confirm again.")

		plain := assertScreenShape(t, m, 80, 26)
		for _, want := range []string{
			"█████", "PLAN  video 50 kbps", "clamped to 50 kbps", "Overwrite canceled.", "confirm again.",
			"╭─ Settings ", "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home  [q] quit",
		} {
			if !strings.Contains(plain, want) {
				t.Errorf("80x26 view missing %q:\n%s", want, plain)
			}
		}
	})

	t.Run("wordmark boundary and minimum size", func(t *testing.T) {
		m, _ := newUIModel(t)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 25})
		if plain := assertScreenShape(t, m, 80, 25); strings.Contains(plain, "██") {
			t.Errorf("80x25 is below the wordmark threshold:\n%s", plain)
		}
		for _, h := range []int{26, 27} {
			m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
			plain := assertScreenShape(t, m, 80, h)
			if !strings.Contains(plain, "█████") {
				t.Errorf("80x%d should show the wordmark:\n%s", h, plain)
			}
			for _, want := range []string{"clip.mov", "CRF 23 quality", "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home  [q] quit"} {
				if !strings.Contains(plain, want) {
					t.Errorf("80x%d view missing %q:\n%s", h, want, plain)
				}
			}
		}
		// 64x26 shows the wordmark too and still fits the plan.
		m.Update(tea.WindowSizeMsg{Width: 64, Height: 26})
		plain := assertScreenShape(t, m, 64, 26)
		for _, want := range []string{"█████", "╭─ Settings ", "PLAN  CRF 23 quality · libx264 · audio 128k", "[↑/↓] move  [←/→] change  [enter] edit/start  [esc] home"} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x26 view missing %q:\n%s", want, plain)
			}
		}
	})

	t.Run("64x20 failure view keeps the note and details", func(t *testing.T) {
		m, _ := newUIModel(t)
		m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
		m.state = stateFailed
		m.plan = EncodePlan{Config: EncodeConfig{InputPath: m.media.InputPath, OutputPath: "out.mp4", GoalMB: 18}}
		m.result = EncodeResult{
			Err:    errors.New("ffmpeg failed on pass 2 of 2"),
			Detail: "line one\nline two\nline three\nline four\nline five\nline six\nline seven\nline eight",
		}
		plain := assertScreenShape(t, m, 64, 20)
		for _, want := range []string{
			"╭─ Encode failed ", "ffmpeg failed on pass 2 of 2", "ffmpeg output",
			"line eight", "Any partial output file was removed.", "unchanged.",
			"[r] settings  [q] quit",
		} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x20 failure view missing %q:\n%s", want, plain)
			}
		}

		// A long wrapped error still keeps the cleanup note visible.
		m.result.Err = errors.New("ffmpeg failed on pass 2 of 2 while writing the output file: the encoder stopped unexpectedly")
		plain = assertScreenShape(t, m, 64, 20)
		for _, want := range []string{"ffmpeg failed on pass 2 of 2", "Any partial output file was removed.", "unchanged.", "[r] settings  [q] quit"} {
			if !strings.Contains(plain, want) {
				t.Errorf("64x20 long-error view missing %q:\n%s", want, plain)
			}
		}
	})
}

func TestHomeMenuPagesAndDefaults(t *testing.T) {
	dir := makePickerTree(t)
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	if m.state != stateHome {
		t.Fatalf("newHomeModel state = %v, want home", m.state)
	}
	if title := m.View().WindowTitle; title != "T-encode" {
		t.Errorf("home WindowTitle = %q, want T-encode", title)
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · home", "● READY", "█████", "terminal video encoder",
		"╭─ Menu ", "▶ Encode a video", "✂ Cut a video", "⚙ Settings", "? Help", "✕ Quit",
		"▌ ▶ Encode a video", "[↑/↓] move  [enter] open  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("home view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "~") || strings.Contains(plain, "NORMAL") {
		t.Errorf("home view should not show editor chrome:\n%s", plain)
	}

	// Letter keys are not shortcuts on the home page.
	pressRune(m, 'j')
	if m.homeCursor != 0 {
		t.Errorf("j should not move the home cursor, got %d", m.homeCursor)
	}
	// Up/Down wrap around the four menu items.
	pressUp(m)
	if m.homeCursor != len(homeItems)-1 {
		t.Errorf("Up from first item should wrap to %d, got %d", len(homeItems)-1, m.homeCursor)
	}
	pressDown(m)
	if m.homeCursor != 0 {
		t.Errorf("Down from last item should wrap to 0, got %d", m.homeCursor)
	}

	// Settings opens the defaults page; Left/Right changes values and the
	// change applies to the next video opened.
	pressDown(m)
	pressDown(m)
	pressEnter(m)
	if m.state != stateDefaults {
		t.Fatalf("Settings item should open defaults, state = %v", m.state)
	}
	if title := m.View().WindowTitle; title != "T-encode · settings" {
		t.Errorf("defaults WindowTitle = %q", title)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ⚙ settings", "video defaults, themes and icons",
		"╭─ Encoding ", "╭─ Appearance ",
		"▌ Format", "Encoder", "Scale", "Audio Bitrate", "2-Pass", "Preset", "‹ Custom ›", "Theme", "Icons",
		"These video defaults are used for the next video you open.",
		"[↑/↓] move  [←/→] change  [esc] back  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("defaults view missing %q:\n%s", want, plain)
		}
	}
	pressRight(m) // Format: mp4 -> mkv
	if m.defaults.format != "mkv" {
		t.Errorf("format default = %q, want mkv", m.defaults.format)
	}
	if !m.encoderAvailable(m.defaults.format, m.defaults.encoder) {
		t.Errorf("encoder default %q is not valid for %q", m.defaults.encoder, m.defaults.format)
	}
	beforeEnc := m.defaults.encoder
	pressDown(m) // Encoder
	pressRight(m)
	if m.defaults.encoder == beforeEnc {
		t.Errorf("Right on Encoder should change the default encoder")
	}
	pressDown(m) // Scale
	pressRight(m)
	pressDown(m) // Audio Bitrate
	pressRight(m)
	pressDown(m) // 2-Pass
	pressRight(m)
	wantEnc := m.defaults.encoder
	if m.defaults.scale != "1080p" || m.defaults.audioBitrate != "96k" || !m.defaults.twoPass {
		t.Fatalf("defaults after cycling = %+v", m.defaults)
	}
	if plain := assertScreenShape(t, m, 100, 32); !strings.Contains(plain, "‹ on ›") {
		t.Errorf("2-Pass default should show on:\n%s", plain)
	}
	pressEscape(m)
	if m.state != stateHome {
		t.Fatalf("esc on defaults should go home, state = %v", m.state)
	}

	// Help page.
	pressDown(m)
	pressDown(m)
	pressDown(m)
	pressEnter(m)
	if m.state != stateHelp {
		t.Fatalf("Help item should open help, state = %v", m.state)
	}
	if title := m.View().WindowTitle; title != "T-encode · help" {
		t.Errorf("help WindowTitle = %q", title)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ? help", "keys and quick guide", "╭─ Help ",
		"Cut", "Goal Size", "2-Pass", "Cancel", "[esc] back  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("help view missing %q:\n%s", want, plain)
		}
	}
	pressEscape(m)
	if m.state != stateHome {
		t.Fatalf("esc on help should go home, state = %v", m.state)
	}

	// Quit item asks Bubble Tea to quit.
	pressUp(m)
	if m.homeCursor != len(homeItems)-1 {
		t.Fatalf("cursor = %d, want Quit", m.homeCursor)
	}
	if cmd := pressEnter(m); cmd == nil {
		t.Error("Quit item should return tea.Quit")
	}

	// Encode a video opens the picker at the start folder. A probed video
	// starts with the defaults chosen on the Settings page.
	pressDown(m)
	if m.homeCursor != 0 {
		t.Fatalf("cursor = %d, want first item", m.homeCursor)
	}
	if cmd := pressEnter(m); cmd != nil {
		t.Errorf("Encode a video should not quit, got cmd %v", cmd)
	}
	if m.picker == nil || !sameFilePath(m.picker.dir, dir) {
		t.Fatalf("picker should open at %q, got %+v", dir, m.picker)
	}
	if title := m.View().WindowTitle; title != "T-encode · open video" {
		t.Errorf("picker WindowTitle = %q", title)
	}
	pickerMoveTo(t, m, entryFile, "b_clip.mp4")
	pressEnter(m)
	if !m.picker.probing {
		t.Fatal("enter on a video should start a probe")
	}
	media := uiMedia(dir)
	media.InputPath = filepath.Join(dir, "b_clip.mp4")
	media.FileName = "b_clip.mp4"
	m.Update(probeDoneMsg{path: media.InputPath, media: media})
	if m.picker != nil || m.state != stateSettings {
		t.Fatalf("probe success should open settings: state=%v picker=%v", m.state, m.picker != nil)
	}
	if m.format != "mkv" || m.encoder != wantEnc || m.scale != "1080p" || m.audioBitrate != "96k" || !m.twoPass {
		t.Errorf("defaults not applied: format=%q encoder=%q (want %q) scale=%q audio=%q twoPass=%v",
			m.format, m.encoder, wantEnc, m.scale, m.audioBitrate, m.twoPass)
	}
	if got, want := m.outputInput.Value(), autoOutputPath(media.InputPath, "mkv"); got != want {
		t.Errorf("output path = %q, want %q", got, want)
	}
	// Esc on the settings screen returns to the home menu.
	pressEscape(m)
	if m.state != stateHome || m.picker != nil {
		t.Errorf("esc on settings should go home: state=%v picker=%v", m.state, m.picker != nil)
	}
}

func TestHomePagesFitSmallScreen(t *testing.T) {
	m := newHomeModel(uiCatalog(), t.TempDir())
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})

	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"T-encode", "terminal video encoder", "╭─ Menu ", "Encode a video", "Cut a video", "Settings", "Help", "Quit", "[↑/↓] move  [enter] open  [q] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 home missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "██") {
		t.Errorf("64x20 home should not show the wordmark:\n%s", plain)
	}

	m.state = stateDefaults
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"╭─ Encoding ", "Format", "Encoder", "Scale", "Audio Bitrate", "2-Pass", "Preset", "‹ Custom ›", "╭─ Appearance ", "Theme", "Icons", "[esc] back"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 defaults missing %q:\n%s", want, plain)
		}
	}

	m.state = stateHelp
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"╭─ Help ", "Encode", "Cut", "Goal Size", "Output", "Quit", "[esc] back"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 help missing %q:\n%s", want, plain)
		}
	}
}

func TestSettingsGroups(t *testing.T) {
	// The Settings page has two groups: Encoding with the video defaults and
	// Appearance with the theme and icon settings. Each note sits under its
	// own group.
	check := func(t *testing.T, m *model, w, h int, wantVideoNote bool) {
		t.Helper()
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m.state = stateDefaults
		m.defaultsFocus = defFormat
		plain := assertScreenShape(t, m, w, h)
		lines := strings.Split(plain, "\n")
		findLine := func(from int, sub string) int {
			t.Helper()
			for i := from; i < len(lines); i++ {
				if strings.Contains(lines[i], sub) {
					return i
				}
			}
			t.Fatalf("%dx%d settings missing %q:\n%s", w, h, sub, plain)
			return -1
		}
		panelBottom := func(top int) int {
			t.Helper()
			for i := top + 1; i < len(lines); i++ {
				if strings.Contains(lines[i], "╰") {
					return i
				}
			}
			t.Fatalf("%dx%d settings has no panel bottom after line %d:\n%s", w, h, top, plain)
			return -1
		}

		encTop := findLine(0, "╭─ Encoding ")
		encBottom := panelBottom(encTop)
		encRows := strings.Join(lines[encTop+1:encBottom], "\n")
		for _, want := range []string{"Format", "Encoder", "Scale", "Audio Bitrate", "2-Pass", "Preset"} {
			if !strings.Contains(encRows, want) {
				t.Errorf("%dx%d Encoding group missing %q:\n%s", w, h, want, plain)
			}
		}
		if strings.Contains(encRows, "Icons") || strings.Contains(encRows, "Theme") {
			t.Errorf("%dx%d Theme and Icons rows should not sit in the Encoding group:\n%s", w, h, plain)
		}

		appTop := findLine(encBottom+1, "╭─ Appearance ")
		appBottom := panelBottom(appTop)
		appRows := strings.Join(lines[appTop+1:appBottom], "\n")
		for _, want := range []string{"Theme", "‹ Tokyo Night ›", "Icons", "‹ "} {
			if !strings.Contains(appRows, want) {
				t.Errorf("%dx%d Appearance group missing %q:\n%s", w, h, want, plain)
			}
		}

		// The video note sits under Encoding, the icon note under Appearance.
		// At 64x20 the six Encoding rows leave room for the Appearance note
		// only, so the video note hides there.
		encNote := strings.Join(lines[encBottom+1:appTop], "\n")
		if wantVideoNote && !strings.Contains(encNote, "These video defaults are used for the next video you open.") {
			t.Errorf("%dx%d video note is not under the Encoding group:\n%s", w, h, plain)
		}
		if !wantVideoNote && strings.Contains(plain, "These video defaults") {
			t.Errorf("%dx%d video note should hide behind the Appearance note:\n%s", w, h, plain)
		}
		appNote := strings.Join(lines[appBottom+1:], "\n")
		if !strings.Contains(appNote, "T-encode Icons font") || strings.Contains(encNote, "T-encode Icons font") {
			t.Errorf("%dx%d icon note is not under the Appearance group:\n%s", w, h, plain)
		}
		if !strings.Contains(plain, " 1/8 ") || !strings.Contains(plain, "▌ Format") {
			t.Errorf("%dx%d settings should focus Format in the Encoding group:\n%s", w, h, plain)
		}
	}
	m := newHomeModel(uiCatalog(), t.TempDir())
	for _, size := range []struct {
		w, h          int
		wantVideoNote bool
	}{{64, 20, false}, {80, 24, true}, {100, 32, true}} {
		check(t, m, size.w, size.h, size.wantVideoNote)
	}

	// Up from the first row wraps to Icons in the Appearance group; Down
	// returns to Format in the Encoding group.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.defaultsFocus = defFormat
	pressUp(m)
	if m.defaultsFocus != defIcons {
		t.Errorf("Up from Format: defaultsFocus = %d, want %d", m.defaultsFocus, defIcons)
	}
	plain := assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "▌ Icons") || !strings.Contains(plain, " 8/8 ") {
		t.Errorf("Icons row should be focused in the Appearance group:\n%s", plain)
	}
	pressDown(m)
	if m.defaultsFocus != defFormat {
		t.Errorf("Down from Icons: defaultsFocus = %d, want %d", m.defaultsFocus, defFormat)
	}
	plain = assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "▌ Format") || !strings.Contains(plain, " 1/8 ") {
		t.Errorf("Format row should be focused in the Encoding group:\n%s", plain)
	}

	// At 64x26 both notes show without the wordmark; at 64x27 the wordmark
	// fits above both groups and all notes.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 26})
	m.defaultsFocus = defIcons
	plain = assertScreenShape(t, m, 64, 26)
	for _, want := range []string{
		"╭─ Encoding ", "╭─ Appearance ", "▌ Icons", " 8/8 ", "‹ Tokyo Night ›",
		"These video defaults are used for the next video you open.", "T-encode Icons font",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x26 settings missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "██") {
		t.Errorf("64x26 settings should not show the wordmark:\n%s", plain)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 27})
	m.defaultsFocus = defIcons
	plain = assertScreenShape(t, m, 64, 27)
	for _, want := range []string{
		"██", "╭─ Encoding ", "╭─ Appearance ", "▌ Icons", " 8/8 ", "‹ Tokyo Night ›",
		"These video defaults are used for the next video you open.", "T-encode Icons font",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x27 settings missing %q:\n%s", want, plain)
		}
	}
}

func TestCompleteAndFailedEscGoHome(t *testing.T) {
	m, _ := newUIModel(t)
	m.percent = 1
	m.plan = EncodePlan{Config: EncodeConfig{InputPath: m.media.InputPath, OutputPath: "out.mp4", GoalMB: 18}}
	m.result = EncodeResult{Success: true, OutputPath: "out.mp4", OutputSize: 4 * bytesPerMB, Elapsed: 12 * time.Second}
	m.state = stateComplete
	if plain := assertScreenShape(t, m, 100, 32); !strings.Contains(plain, "[r] settings  [q] quit  [esc] home") {
		t.Errorf("complete footer missing home hint:\n%s", plain)
	}
	if cmd := pressEscape(m); cmd != nil {
		t.Errorf("esc on complete should not quit, got cmd %v", cmd)
	}
	if m.state != stateHome {
		t.Fatalf("esc on complete should go home, state = %v", m.state)
	}
	if title := m.View().WindowTitle; title != "T-encode" {
		t.Errorf("home WindowTitle = %q, want T-encode", title)
	}

	m, _ = newUIModel(t)
	m.plan = EncodePlan{Config: EncodeConfig{InputPath: m.media.InputPath, OutputPath: "out.mp4"}}
	m.result = EncodeResult{Err: errors.New("ffmpeg failed")}
	m.state = stateFailed
	if cmd := pressEscape(m); cmd != nil {
		t.Errorf("esc on failed should not quit, got cmd %v", cmd)
	}
	if m.state != stateHome {
		t.Fatalf("esc on failed should go home, state = %v", m.state)
	}

	// q still quits from complete and failed.
	m, _ = newUIModel(t)
	m.state = stateFailed
	if cmd := pressRune(m, 'q'); cmd == nil {
		t.Error("q on failed should return tea.Quit")
	}
}

func TestCutFlowAndViews(t *testing.T) {
	dir := makePickerTree(t)
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})

	// Home → Cut a video opens the picker for a cut.
	pressDown(m)
	if m.homeCursor != 1 {
		t.Fatalf("home cursor = %d, want Cut a video", m.homeCursor)
	}
	if cmd := pressEnter(m); cmd != nil {
		t.Errorf("Cut a video should not quit, got cmd %v", cmd)
	}
	if m.picker == nil || !m.pickForCut {
		t.Fatalf("Cut a video should open the picker for a cut: picker=%v pickForCut=%v", m.picker != nil, m.pickForCut)
	}
	pickerMoveTo(t, m, entryFile, "b_clip.mp4")
	pressEnter(m)
	if !m.picker.probing {
		t.Fatal("enter on a video should start a probe")
	}
	media := uiMedia(dir)
	media.InputPath = filepath.Join(dir, "b_clip.mp4")
	media.FileName = "b_clip.mp4"
	m.Update(probeDoneMsg{path: media.InputPath, media: media})
	if m.picker != nil || m.state != stateCut {
		t.Fatalf("probe success should open the cut screen: state=%v picker=%v", m.state, m.picker != nil)
	}
	if title := m.View().WindowTitle; title != "T-encode · cut" {
		t.Errorf("cut WindowTitle = %q, want T-encode · cut", title)
	}
	plain := assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ✂ cut", " 1/4 ● READY", "█████", "b_clip.mp4", "10.00 MB · 00:01:00 · 1920×1080",
		"╭─ Cut ", "▌ Start", "End", "Output Path", "▸ Start Cut",
		"[ blank = 00:00:00 ]", "[ blank = 00:01:00 ]", "b_clip_cut.mp4",
		"Set Start or End, or both.", "Fast cut: no re-encode, starts at the nearest keyframe before Start;", "longer than requested.",
		"[↑/↓] move  [enter] edit/start  [esc] home  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Goal Size") || strings.Contains(plain, "Encoder") {
		t.Errorf("cut view should not show encode settings:\n%s", plain)
	}

	// Enter on Start Cut with both times blank is rejected.
	pressUp(m) // wraps to Start Cut
	if m.cutFocus != cutRowGo {
		t.Fatalf("cutFocus = %d, want Start Cut", m.cutFocus)
	}
	if cmd := pressEnter(m); cmd != nil || m.state != stateCut {
		t.Fatalf("blank cut must not start: cmd=%v state=%v", cmd != nil, m.state)
	}
	if m.status.kind != statusError || !strings.Contains(m.status.text, "Set Start or End") {
		t.Fatalf("blank cut status = %+v", m.status)
	}

	// Start: 2 seconds.
	pressDown(m) // wraps to Start
	if m.cutFocus != cutRowStart {
		t.Fatalf("cutFocus = %d, want Start", m.cutFocus)
	}
	pressEnter(m)
	if !m.cutEditing || m.cutEditRow != cutRowStart {
		t.Fatal("Enter on Start should start editing")
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"● EDITING", " 1/4 ", "[enter] save  [esc] cancel  [←/→] cursor  [ctrl+c] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut editing view missing %q:\n%s", want, plain)
		}
	}
	pressText(m, "2")
	pressEnter(m)
	if m.cutEditing || m.cutStartInput.Value() != "2" {
		t.Fatalf("start commit failed: editing=%v value=%q status=%+v", m.cutEditing, m.cutStartInput.Value(), m.status)
	}
	plain = plainView(m)
	if !strings.Contains(plain, "CUT  00:00:02 → 00:01:00 · 58.0 s clip · no re-encode") {
		t.Errorf("start-only plan note wrong:\n%s", plain)
	}

	// End: invalid text stays in edit mode; Esc restores the old value.
	pressDown(m) // End
	pressEnter(m)
	pressText(m, "nope")
	pressEnter(m)
	if !m.cutEditing {
		t.Fatal("invalid End must keep edit mode open")
	}
	if m.status.kind != statusError || !strings.Contains(m.status.text, "End must be a time like 90, 1:30, or 00:01:30.") {
		t.Errorf("invalid End status = %+v", m.status)
	}
	if got := strings.Count(plainView(m), "End must be a time like 90, 1:30, or 00:01:30."); got != 1 {
		t.Errorf("End validation error shown %d times, want 1:\n%s", got, plainView(m))
	}
	pressEscape(m)
	if m.cutEditing || m.cutEndInput.Value() != "" {
		t.Fatalf("Esc should restore End: editing=%v value=%q", m.cutEditing, m.cutEndInput.Value())
	}
	if strings.Contains(plainView(m), "End must be a time") {
		t.Errorf("End error should clear after cancel:\n%s", plainView(m))
	}

	// End: 8 seconds.
	pressEnter(m)
	pressText(m, "8")
	pressEnter(m)
	if m.cutEditing || m.cutEndInput.Value() != "8" {
		t.Fatalf("end commit failed: editing=%v value=%q status=%+v", m.cutEditing, m.cutEndInput.Value(), m.status)
	}
	plain = plainView(m)
	for _, want := range []string{"[ 2 ]", "[ 8 ]", "CUT  00:00:02 → 00:00:08 · 6.0 s clip · no re-encode"} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut plan missing %q:\n%s", want, plain)
		}
	}

	// Output Path: a bare name gets the source extension.
	pressDown(m) // Output Path
	if m.cutFocus != cutRowOutput {
		t.Fatalf("cutFocus = %d, want Output Path", m.cutFocus)
	}
	pressEnter(m)
	pressCtrl(m, 'u')
	pressText(m, filepath.Join(dir, "clip_cut"))
	pressEnter(m)
	wantOut := filepath.Join(dir, "clip_cut.mp4")
	if got := m.cutOutputInput.Value(); got != wantOut {
		t.Fatalf("cut output = %q, want %q", got, wantOut)
	}
	if m.cutEditing || m.status.kind != statusNotice || !strings.Contains(m.status.text, "Output extension set to .mp4") {
		t.Errorf("output commit state wrong: editing=%v status=%+v", m.cutEditing, m.status)
	}

	// An existing output file asks before overwriting.
	if err := os.WriteFile(wantOut, []byte("old output"), 0o644); err != nil {
		t.Fatal(err)
	}
	pressDown(m) // Start Cut
	pressEnter(m)
	if !m.confirmOverwrite || m.pendingCut == nil || m.state != stateCut {
		t.Fatalf("existing output should open confirmation: confirm=%v pending=%v state=%v", m.confirmOverwrite, m.pendingCut != nil, m.state)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{"● CONFIRM", "Overwrite existing file?", "clip_cut.mp4", "[y] overwrite  [n/esc] cancel  [q] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut confirm view missing %q:\n%s", want, plain)
		}
	}
	pressRune(m, 'n')
	if m.confirmOverwrite || m.pendingCut != nil {
		t.Errorf("n should cancel the cut confirmation: confirm=%v pending=%v", m.confirmOverwrite, m.pendingCut != nil)
	}
	if m.status.kind != statusInfo || !strings.Contains(m.status.text, "Overwrite canceled") {
		t.Errorf("cut overwrite cancel status = %+v", m.status)
	}
	if _, err := os.Stat(wantOut); err != nil {
		t.Errorf("existing output should remain after cancel: %v", err)
	}
	// Enter reopens, y removes the old file and starts the cut.
	pressEnter(m)
	if !m.confirmOverwrite {
		t.Fatal("Enter on Start Cut should ask again")
	}
	cmd := pressRune(m, 'y')
	if cmd == nil || m.state != stateEncoding || m.job != jobCut {
		t.Fatalf("y should start the cut: cmd=%v state=%v job=%v", cmd != nil, m.state, m.job)
	}
	if _, err := os.Stat(wantOut); !os.IsNotExist(err) {
		t.Errorf("old output should be removed before the cut starts: %v", err)
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ✂ cutting", "● CUTTING", " cut ", "╭─ Cutting ", "Cutting video",
		"00:00:02 → 00:00:08 · 6.0 s clip · no re-encode", "clip_cut.mp4",
		"[c] cancel  [ctrl+c] cancel & quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut progress view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Cut failed") || strings.Contains(plain, "Encode") {
		t.Errorf("cut progress view should not mention encoding:\n%s", plain)
	}

	// Progress updates reuse the encode progress fields.
	m.Update(encodeProgressMsg{progress: EncodeProgress{Pass: 1, Passes: 1, OutTime: 3, Duration: 6, Speed: 100, Fraction: 0.5}})
	if m.percent != 0.5 || !m.hasETA {
		t.Errorf("cut progress state wrong: percent=%v hasETA=%v", m.percent, m.hasETA)
	}
	if plain = plainView(m); !strings.Contains(plain, "50%") {
		t.Errorf("cut progress view should show 50%%:\n%s", plain)
	}

	// Canceling returns to the cut screen and keeps the times.
	m.Update(encodeDoneMsg{result: EncodeResult{Canceled: true}})
	if m.state != stateCut || m.job != jobCut {
		t.Fatalf("canceled cut should return to the cut screen: state=%v job=%v", m.state, m.job)
	}
	if m.status.kind != statusInfo || !strings.Contains(m.status.text, "Cut canceled. Partial output was removed.") {
		t.Errorf("canceled cut status = %+v", m.status)
	}
	if m.cutStartInput.Value() != "2" || m.cutEndInput.Value() != "8" {
		t.Errorf("cut times should be kept after cancel: %q %q", m.cutStartInput.Value(), m.cutEndInput.Value())
	}
	if plain = plainView(m); !strings.Contains(plain, "Cut canceled. Partial output was removed.") || !strings.Contains(plain, "[ 2 ]") {
		t.Errorf("cut screen after cancel missing status or times:\n%s", plain)
	}

	// Completion view for a cut shows the clip range, not a target size.
	m.state = stateComplete
	m.job = jobCut
	m.percent = 1
	m.cutPlan = CutPlan{Config: CutConfig{InputPath: media.InputPath, OutputPath: wantOut, Start: 2, End: 8, ClipLength: 6, SourceDuration: 60}}
	m.result = EncodeResult{Success: true, OutputPath: "clip_cut.mp4", OutputSize: 2 * bytesPerMB, OutputDuration: 9.035, Elapsed: 3 * time.Second}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ✓ complete", "● COMPLETE", " 100% ", "╭─ Cut complete ", "Cut finished",
		"clip_cut.mp4", "2.00 MB", "00:00:02 → 00:00:08 · 6.0 s", "File length", "00:00:09.035 · +3.0 s lead-in",
		"80.0% vs original (10.00 MB → 2.00 MB)",
		"Cut time", "00:00:03", "[r] edit cut  [q] quit  [esc] home",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut complete view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Target size") || strings.Contains(plain, "Encode time") || strings.Contains(plain, "Encode complete") {
		t.Errorf("cut complete view should not show encode-only fields:\n%s", plain)
	}

	// r returns to the cut form with the chosen values kept.
	if cmd := pressRune(m, 'r'); cmd != nil || m.state != stateCut {
		t.Fatalf("r on a finished cut should return to the cut screen: state=%v cmd=%v", m.state, cmd != nil)
	}
	if title := m.View().WindowTitle; title != "T-encode · cut" {
		t.Errorf("WindowTitle after r = %q, want T-encode · cut", title)
	}
	plain = plainView(m)
	for _, want := range []string{"[ 2 ]", "[ 8 ]", "clip_cut.mp4"} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut screen after r missing %q:\n%s", want, plain)
		}
	}

	// Failed cut view uses cut wording and r returns to the cut form.
	m.state = stateFailed
	m.job = jobCut
	m.result = EncodeResult{
		Err:    errors.New("ffmpeg could not finish the cut"),
		Detail: "Error opening output file clip_cut.mp4\nNo such file or directory",
	}
	plain = assertScreenShape(t, m, 100, 32)
	for _, want := range []string{
		"T-encode · ✗ failed", "● FAILED", "╭─ Cut failed ", "ffmpeg could not finish the cut", "ffmpeg output",
		"No such file or directory", "Any partial output file was removed", "[r] edit cut  [q] quit  [esc] home",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut failed view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Encode failed") || strings.Contains(plain, "Encoding failed") {
		t.Errorf("cut failed view should not mention encoding:\n%s", plain)
	}
	if cmd := pressRune(m, 'r'); cmd != nil || m.state != stateCut {
		t.Fatalf("r on a failed cut should return to the cut screen: state=%v cmd=%v", m.state, cmd != nil)
	}

	// Esc leaves the cut screen for home and clears cut state.
	pressEscape(m)
	if m.state != stateHome || m.job != jobEncode {
		t.Errorf("Esc on cut should go home: state=%v job=%v", m.state, m.job)
	}
}

func TestCutValidationErrors(t *testing.T) {
	dir := t.TempDir()
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	media := uiMedia(dir)
	m.adoptCutMedia(media)

	// Live cross-field error: Start after End.
	m.cutStartInput.SetValue("10")
	m.cutEndInput.SetValue("5")
	if plain := plainView(m); !strings.Contains(plain, "Start must be before End.") {
		t.Errorf("live error for Start after End missing:\n%s", plain)
	}
	// Committing the same invalid value keeps edit mode open and shows the error once.
	m.cutFocus = cutRowEnd
	m.cutEditing = true
	m.cutEditRow = cutRowEnd
	m.cutEditBefore = "5"
	m.commitCutEdit()
	if !m.cutEditing {
		t.Error("invalid End must keep edit mode open")
	}
	if got := strings.Count(plainView(m), "Start must be before End."); got != 1 {
		t.Errorf("validation error shown %d times, want 1:\n%s", got, plainView(m))
	}
	m.cutEditing = false
	m.cutEndInput.Blur()

	// End past the end of the video.
	m.cutStartInput.SetValue("2")
	m.cutEndInput.SetValue("61")
	m.clearStatus()
	if plain := plainView(m); !strings.Contains(plain, "End is past the end of the video (00:01:00).") {
		t.Errorf("live error for End past duration missing:\n%s", plain)
	}

	// Start at or after the end of the video.
	m.cutStartInput.SetValue("70")
	m.cutEndInput.SetValue("")
	if plain := plainView(m); !strings.Contains(plain, "Start must be before the end of the video (00:01:00).") {
		t.Errorf("live error for late Start missing:\n%s", plain)
	}

	// Output equal to the input is rejected when starting.
	m.cutStartInput.SetValue("2")
	m.cutEndInput.SetValue("8")
	m.cutOutputInput.SetValue(media.InputPath)
	m.clearStatus()
	if cmd := m.requestStartCut(); cmd != nil || m.state != stateCut {
		t.Fatalf("output equal to input must not start: cmd=%v state=%v", cmd != nil, m.state)
	}
	if m.status.kind != statusError || !strings.Contains(m.status.text, "different from the input file") {
		t.Errorf("same-path status = %+v", m.status)
	}

	// Missing output folder is rejected.
	m.cutOutputInput.SetValue(filepath.Join(dir, "missing", "out.mov"))
	m.clearStatus()
	if cmd := m.requestStartCut(); cmd != nil || !strings.Contains(m.status.text, "output folder does not exist") {
		t.Errorf("missing-folder status = %+v cmd=%v", m.status, cmd != nil)
	}

	// Output path that is a folder is rejected.
	folder := filepath.Join(dir, "folder.mp4")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.cutOutputInput.SetValue(folder)
	m.clearStatus()
	if cmd := m.requestStartCut(); cmd != nil || !strings.Contains(m.status.text, "is a folder") {
		t.Errorf("folder output status = %+v cmd=%v", m.status, cmd != nil)
	}

	// Esc while editing restores the old value and clears the error.
	m.cutOutputInput.SetValue(filepath.Join(dir, "clip_cut.mp4"))
	m.cutFocus = cutRowEnd
	m.cutEditing = true
	m.cutEditRow = cutRowEnd
	m.cutEditBefore = "8"
	m.cutEndInput.SetValue("99")
	m.commitCutEdit()
	if !m.cutEditing || m.status.kind != statusError {
		t.Fatalf("End 99 should be rejected: editing=%v status=%+v", m.cutEditing, m.status)
	}
	pressEscape(m)
	if m.cutEditing || m.cutEndInput.Value() != "8" || m.status.kind != statusNone {
		t.Errorf("Esc should restore End and clear status: editing=%v value=%q status=%+v", m.cutEditing, m.cutEndInput.Value(), m.status)
	}
}

func TestCutScreenFitsSmallScreen(t *testing.T) {
	dir := t.TempDir()
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	m.adoptCutMedia(uiMedia(dir))

	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{
		"T-encode · ✂ cut", " 1/4 ● READY", "╭─ Cut ", "▌ Start", "End", "Output Path", "▸ Start Cut",
		"[ blank = 00:00:00 ]", "[ blank = 00:01:00 ]",
		"Fast cut: no re-encode", "Set Start or End, or both.",
		"[↑/↓] move  [enter] edit/start  [esc] home  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 cut view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "██") {
		t.Errorf("64x20 cut view should not show the wordmark:\n%s", plain)
	}

	// With a valid range the cut plan note fits at the minimum width.
	m.cutStartInput.SetValue("2")
	m.cutEndInput.SetValue("8")
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{
		"CUT  00:00:02 → 00:00:08 · 6.0 s clip · no re-encode",
		"Fast cut: no re-encode",
		"[↑/↓] move  [enter] edit/start  [esc] home  [q] quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 cut plan missing %q:\n%s", want, plain)
		}
	}

	// Editing shows the editing hints in full at 64 columns.
	m.cutFocus = cutRowStart
	m.cutEditing = true
	m.cutEditRow = cutRowStart
	m.cutEditBefore = "2"
	m.configureInput(&m.cutStartInput)
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"● EDITING", "[enter] save  [esc] cancel  [←/→] cursor  [ctrl+c] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 cut editing view missing %q:\n%s", want, plain)
		}
	}

	// The overwrite question uses the cut output path.
	m.cutEditing = false
	m.cutStartInput.Blur()
	m.cutOutputInput.SetValue(filepath.Join(dir, "clip_cut.mp4"))
	m.pendingCut = &CutPlan{Config: CutConfig{InputPath: m.media.InputPath, OutputPath: filepath.Join(dir, "clip_cut.mp4"), Start: 2, End: 8, ClipLength: 6}}
	m.confirmOverwrite = true
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"● CONFIRM", "Overwrite existing file?", "clip_cut.mp4", "[y] overwrite  [n/esc] cancel  [q] quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 cut confirm missing %q:\n%s", want, plain)
		}
	}

	// The cut complete view, including the real file length, fits at 64x20.
	m.confirmOverwrite = false
	m.pendingCut = nil
	m.state = stateComplete
	m.percent = 1
	m.cutPlan = CutPlan{Config: CutConfig{InputPath: m.media.InputPath, OutputPath: filepath.Join(dir, "clip_cut.mp4"), Start: 2, End: 8, ClipLength: 6, SourceDuration: 60}}
	m.result = EncodeResult{Success: true, OutputPath: filepath.Join(dir, "clip_cut.mp4"), OutputSize: 2 * bytesPerMB, OutputDuration: 9.035, Elapsed: 3 * time.Second}
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{
		"T-encode · ✓ complete", " 100% ● COMPLETE", "╭─ Cut complete ", "Cut finished",
		"Clip", "00:00:02 → 00:00:08 · 6.0 s", "File length", "00:00:09.035 · +3.0 s lead-in",
		"Cut time", "[r] edit cut  [q] quit  [esc] home",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 cut complete view missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "██") {
		t.Errorf("64x20 cut complete view should not show the wordmark:\n%s", plain)
	}
}

func TestCutRelativeOutputBesideSource(t *testing.T) {
	dir := t.TempDir()
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	media := uiMedia(dir)
	media.InputPath = filepath.Join(dir, "clip.mov")
	media.FileName = "clip.mov"
	m.adoptCutMedia(media)

	m.cutStartInput.SetValue("1")
	m.cutEndInput.SetValue("2")
	m.cutOutputInput.SetValue("trimmed")
	cmd := m.requestStartCut()
	if cmd == nil || m.state != stateEncoding || m.job != jobCut {
		t.Fatalf("relative cut output should start: cmd=%v state=%v job=%v status=%+v", cmd != nil, m.state, m.job, m.status)
	}
	want := filepath.Join(dir, "trimmed.mov")
	if got := m.cutPlan.Config.OutputPath; got != want {
		t.Errorf("relative Output Path resolved to %q, want %q (beside the source)", got, want)
	}
	if got := m.cutOutputInput.Value(); got != "trimmed.mov" {
		t.Errorf("output field = %q, want trimmed.mov", got)
	}

	// Editing an empty time field shows the same hint as the idle row.
	m.adoptCutMedia(media)
	m.cutFocus = cutRowStart
	m.cutEditing = true
	m.cutEditRow = cutRowStart
	m.cutEditBefore = ""
	m.configureInput(&m.cutStartInput)
	if plain := plainView(m); !strings.Contains(plain, "blank = 00:00:00") {
		t.Errorf("editing an empty Start should show its blank hint:\n%s", plain)
	}
}

func TestLogoSpellsTEncode(t *testing.T) {
	logo := buildLogo()
	for i, row := range logo {
		if w := ansi.StringWidth(row); w != 47 {
			t.Errorf("logo row %d width = %d, want 47: %q", i, w, row)
		}
	}
	// The hyphen sits between the T and "encode".
	hyphenRow := logoGlyphs['t'][2] + " " + logoGlyphs['-'][2] + " " + logoGlyphs['e'][2]
	if !strings.HasPrefix(logo[2], hyphenRow) {
		t.Errorf("logo row 3 should start with T-encode's hyphen, got %q", logo[2])
	}
}

func TestPlainSymbolIconsAndScreenAccents(t *testing.T) {
	// Every icon is one cell wide, so the row and header layout stays exact.
	icons := map[string]string{
		"encode": iconEncode, "cut": iconCut, "settings": iconSettings,
		"help": iconHelp, "quit": iconQuit, "done": iconDone, "failed": iconFailed,
	}
	for name, icon := range icons {
		if w := ansi.StringWidth(icon); w != 1 {
			t.Errorf("%s icon %q width = %d, want 1", name, icon, w)
		}
	}

	pal := themes[defaultTheme].pal
	dir := makePickerTree(t)
	header := func(m *model) string {
		return strings.Split(plainView(m), "\n")[0]
	}
	checkAccent := func(where string, m *model, want color.Color) {
		t.Helper()
		if got := m.accent(); got != want {
			t.Errorf("%s accent = %v, want %v", where, got, want)
		}
	}

	// 64x20 home shows all five icons next to their labels and descriptions.
	home := newHomeModel(uiCatalog(), dir)
	home.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	plain := assertScreenShape(t, home, 64, 20)
	for _, want := range []string{
		"▌ ▶ Encode a video", "pick a video file and encode it",
		"✂ Cut a video", "cut out a clip, no re-encode",
		"⚙ Settings", "themes, icons and video defaults",
		"? Help", "keys and quick guide",
		"✕ Quit", "close T-encode",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 home missing %q:\n%s", want, plain)
		}
	}
	checkAccent("home", home, pal.blue)
	if h := header(home); !strings.Contains(h, "T-encode · home") || strings.Contains(h, "▶") {
		t.Errorf("home header = %q, want no section icon", h)
	}

	// Each home icon carries the accent color of the screen it opens.
	wantItems := []struct {
		icon   string
		accent accentKey
		label  string
	}{
		{iconEncode, accentBlue, "Encode a video"},
		{iconCut, accentYellow, "Cut a video"},
		{iconSettings, accentPurple, "Settings"},
		{iconHelp, accentCyan, "Help"},
		{iconQuit, accentRed, "Quit"},
	}
	if len(homeItems) != len(wantItems) {
		t.Fatalf("homeItems = %d, want %d", len(homeItems), len(wantItems))
	}
	for i, want := range wantItems {
		item := homeItems[i]
		if item.style.icon != want.icon || item.style.accent != want.accent || item.label != want.label {
			t.Errorf("homeItems[%d] = %q %v %q, want %q %v %q", i, item.style.icon, item.style.accent, item.label, want.icon, want.accent, want.label)
		}
	}

	// Encode screen: blue accent, play icon in the header.
	enc, _ := newUIModel(t) // opens on the encode screen at 100x32
	if enc.state != stateSettings {
		t.Fatalf("newUIModel state = %v, want encode settings", enc.state)
	}
	checkAccent("encode", enc, pal.blue)
	if h := header(enc); !strings.Contains(h, "T-encode · ▶ encode") {
		t.Errorf("encode header = %q", h)
	}
	// The editing cursor takes the accent of the screen too.
	enc.focus = rowGoal
	pressEnter(enc)
	if !enc.editing {
		t.Fatal("Enter on Goal Size should start editing")
	}
	if got := enc.goalInput.Styles().Cursor.Color; got != pal.blue {
		t.Errorf("encode edit cursor = %v, want blue", got)
	}
	pressEscape(enc)
	if enc.editing {
		t.Fatal("Esc should cancel editing the goal field")
	}

	// Settings (defaults) page: purple accent, gear icon in the header.
	def := newHomeModel(uiCatalog(), dir)
	def.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	pressDown(def)
	pressDown(def)
	pressEnter(def)
	if def.state != stateDefaults {
		t.Fatalf("state = %v, want defaults", def.state)
	}
	checkAccent("settings", def, pal.purple)
	if h := header(def); !strings.Contains(h, "T-encode · ⚙ settings") {
		t.Errorf("settings header = %q", h)
	}

	// Help page: cyan accent, question-mark icon in the header.
	help := newHomeModel(uiCatalog(), dir)
	help.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	pressDown(help)
	pressDown(help)
	pressDown(help)
	pressEnter(help)
	if help.state != stateHelp {
		t.Fatalf("state = %v, want help", help.state)
	}
	checkAccent("help", help, pal.cyan)
	if h := header(help); !strings.Contains(h, "T-encode · ? help") {
		t.Errorf("help header = %q", h)
	}

	// Cut flow: the picker and the cut screen both use the yellow accent and
	// the scissors icon; the encode picker uses blue and the play icon.
	cut := newHomeModel(uiCatalog(), dir)
	cut.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	pressDown(cut) // Cut a video
	pressEnter(cut)
	if cut.picker == nil || !cut.pickForCut {
		t.Fatal("Cut a video should open the cut picker")
	}
	checkAccent("cut picker", cut, pal.yellow)
	if h := header(cut); !strings.Contains(h, "T-encode · ✂ open video") {
		t.Errorf("cut picker header = %q", h)
	}
	pressRune(cut, '/')
	if cut.picker == nil || !cut.picker.editing {
		t.Fatal("/ should open the picker path field")
	}
	if got := cut.picker.pathInput.Styles().Cursor.Color; got != pal.yellow {
		t.Errorf("cut picker cursor = %v, want yellow", got)
	}
	pressEscape(cut)
	if cut.picker == nil || cut.picker.editing {
		t.Fatal("Esc should close the picker path field and keep the picker open")
	}
	pickerMoveTo(t, cut, entryFile, "b_clip.mp4")
	pressEnter(cut)
	cutMedia := uiMedia(dir)
	cutMedia.InputPath = filepath.Join(dir, "b_clip.mp4")
	cutMedia.FileName = "b_clip.mp4"
	cut.Update(probeDoneMsg{path: cutMedia.InputPath, media: cutMedia})
	if cut.state != stateCut {
		t.Fatalf("state = %v, want cut", cut.state)
	}
	checkAccent("cut", cut, pal.yellow)
	if h := header(cut); !strings.Contains(h, "T-encode · ✂ cut") {
		t.Errorf("cut header = %q", h)
	}
	pressEnter(cut) // focus is on Start
	if !cut.cutEditing || cut.cutEditRow != cutRowStart {
		t.Fatal("Enter on Start should start editing")
	}
	if got := cut.cutStartInput.Styles().Cursor.Color; got != pal.yellow {
		t.Errorf("cut edit cursor = %v, want yellow", got)
	}
	pressEscape(cut)
	if cut.cutEditing {
		t.Fatal("Esc should cancel editing the cut Start")
	}

	// Working screens keep their job accent: blue encoding, yellow cutting.
	enc.state = stateEncoding
	enc.job = jobEncode
	checkAccent("encoding", enc, pal.blue)
	if h := header(enc); !strings.Contains(h, "T-encode · ▶ encoding") {
		t.Errorf("encoding header = %q", h)
	}
	cut.state = stateEncoding
	cut.job = jobCut
	checkAccent("cutting", cut, pal.yellow)
	if h := header(cut); !strings.Contains(h, "T-encode · ✂ cutting") {
		t.Errorf("cutting header = %q", h)
	}

	// Completion is green and failure is red; both still fit 100x32.
	enc.state = stateComplete
	enc.percent = 1
	enc.result = EncodeResult{Success: true, OutputPath: filepath.Join(dir, "clip.mp4"), OutputSize: bytesPerMB, Elapsed: time.Second}
	checkAccent("complete", enc, pal.green)
	if plain = assertScreenShape(t, enc, 100, 32); !strings.Contains(plain, "T-encode · ✓ complete") {
		t.Errorf("complete header missing:\n%s", plain)
	}
	enc.state = stateFailed
	enc.result = EncodeResult{Err: errors.New("boom")}
	checkAccent("failed", enc, pal.red)
	if plain = assertScreenShape(t, enc, 100, 32); !strings.Contains(plain, "T-encode · ✗ failed") {
		t.Errorf("failed header missing:\n%s", plain)
	}

	// The overwrite question uses the yellow warning accent on any screen.
	conf, _ := newUIModel(t)
	conf.confirmOverwrite = true
	conf.pendingPlan = EncodePlan{Config: EncodeConfig{InputPath: filepath.Join(dir, "clip.mov"), OutputPath: filepath.Join(dir, "out.mp4"), Format: "mp4"}}
	checkAccent("confirm", conf, pal.yellow)
	if h := header(conf); !strings.Contains(h, "● CONFIRM") {
		t.Errorf("confirm header = %q", h)
	}
}
