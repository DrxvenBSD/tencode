package main

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestMain keeps the Icons default the same on every machine. Tests that need
// the icon font switch iconFontAvailable or the Icons setting themselves.
func TestMain(m *testing.M) {
	iconFontAvailable = func() bool { return false }
	os.Exit(m.Run())
}

func TestIconFontHomeAndHeaders(t *testing.T) {
	dir := makePickerTree(t)
	header := func(m *model) string {
		return strings.Split(plainView(m), "\n")[0]
	}

	// Every home item has a glyph; complete and failed keep their plain marks.
	wantGlyphs := []string{iconFontEncode, iconFontCut, iconFontSettings, iconFontHelp, iconFontQuit}
	if len(homeItems) != len(wantGlyphs) {
		t.Fatalf("homeItems = %d, want %d", len(homeItems), len(wantGlyphs))
	}
	for i, want := range wantGlyphs {
		if homeItems[i].style.glyph != want {
			t.Errorf("homeItems[%d] glyph = %q, want %q", i, homeItems[i].style.glyph, want)
		}
	}
	if styleDone.glyph != "" || styleFailed.glyph != "" {
		t.Error("complete and failed styles must keep plain symbols in icon font mode")
	}
	for name, glyph := range map[string]string{
		"encode": iconFontEncode, "cut": iconFontCut, "settings": iconFontSettings,
		"help": iconFontHelp, "quit": iconFontQuit,
	} {
		if w := ansi.StringWidth(glyph); w != 1 {
			t.Errorf("%s glyph width = %d, want 1", name, w)
		}
	}

	// Without the installed font, a new model starts in plain-symbol mode.
	home := newHomeModel(uiCatalog(), dir)
	home.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	if home.useIconFont() {
		t.Fatal("new model should use plain symbols when the font is not installed")
	}
	if plain := assertScreenShape(t, home, 64, 20); !strings.Contains(plain, "▌ ▶ Encode a video") {
		t.Fatalf("plain home missing the play icon:\n%s", plain)
	}

	// Icon font mode draws the five glyphs in the 64x20 home menu.
	home.icons = iconModeFont
	plain := assertScreenShape(t, home, 64, 20)
	for _, want := range []string{
		"▌ " + iconFontEncode + " Encode a video",
		iconFontCut + " Cut a video",
		iconFontSettings + " Settings",
		iconFontHelp + " Help",
		iconFontQuit + " Quit",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("icon font home missing %q:\n%s", want, plain)
		}
	}
	for _, unwanted := range []string{iconEncode, iconCut, iconSettings, iconHelp, iconQuit} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("icon font home should not show plain %q:\n%s", unwanted, plain)
		}
	}
	if h := header(home); !strings.Contains(h, "T-encode · home") {
		t.Errorf("home header = %q", h)
	}

	// Settings and help pages draw their glyphs in the header.
	screen := newHomeModel(uiCatalog(), dir)
	screen.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	screen.icons = iconModeFont
	pressDown(screen)
	pressDown(screen)
	pressEnter(screen)
	if screen.state != stateDefaults {
		t.Fatalf("state = %v, want defaults", screen.state)
	}
	if h := header(screen); !strings.Contains(h, "T-encode · "+iconFontSettings+" settings") {
		t.Errorf("settings header = %q", h)
	}
	pressEscape(screen)
	pressDown(screen)
	pressDown(screen)
	pressDown(screen)
	pressEnter(screen)
	if screen.state != stateHelp {
		t.Fatalf("state = %v, want help", screen.state)
	}
	if h := header(screen); !strings.Contains(h, "T-encode · "+iconFontHelp+" help") {
		t.Errorf("help header = %q", h)
	}

	// The encode picker uses the play glyph; the encode screens follow.
	pick := newHomeModel(uiCatalog(), dir)
	pick.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	pick.icons = iconModeFont
	pressEnter(pick) // Encode a video
	if pick.picker == nil {
		t.Fatal("Encode a video should open the picker")
	}
	if h := header(pick); !strings.Contains(h, "T-encode · "+iconFontEncode+" open video") {
		t.Errorf("encode picker header = %q", h)
	}
	pressEscape(pick)

	enc, _ := newUIModel(t)
	enc.icons = iconModeFont
	if h := header(enc); !strings.Contains(h, "T-encode · "+iconFontEncode+" encode") {
		t.Errorf("encode header = %q", h)
	}
	enc.state = stateEncoding
	enc.job = jobEncode
	if h := header(enc); !strings.Contains(h, "T-encode · "+iconFontEncode+" encoding") {
		t.Errorf("encoding header = %q", h)
	}

	// The cut picker, cut screen, and cutting screen use the scissors glyph.
	cut := newHomeModel(uiCatalog(), dir)
	cut.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	cut.icons = iconModeFont
	pressDown(cut)
	pressEnter(cut)
	if cut.picker == nil || !cut.pickForCut {
		t.Fatal("Cut a video should open the cut picker")
	}
	if h := header(cut); !strings.Contains(h, "T-encode · "+iconFontCut+" open video") {
		t.Errorf("cut picker header = %q", h)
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
	if h := header(cut); !strings.Contains(h, "T-encode · "+iconFontCut+" cut") {
		t.Errorf("cut header = %q", h)
	}
	cut.state = stateEncoding
	cut.job = jobCut
	if h := header(cut); !strings.Contains(h, "T-encode · "+iconFontCut+" cutting") {
		t.Errorf("cutting header = %q", h)
	}

	// Complete and failed keep the plain check and cross marks.
	enc.state = stateComplete
	enc.percent = 1
	enc.result = EncodeResult{Success: true, OutputPath: filepath.Join(dir, "clip.mp4"), OutputSize: bytesPerMB, Elapsed: time.Second}
	if plain = assertScreenShape(t, enc, 100, 32); !strings.Contains(plain, "T-encode · ✓ complete") {
		t.Errorf("complete header missing:\n%s", plain)
	}
	enc.state = stateFailed
	enc.result = EncodeResult{Err: errors.New("boom")}
	if plain = assertScreenShape(t, enc, 100, 32); !strings.Contains(plain, "T-encode · ✗ failed") {
		t.Errorf("failed header missing:\n%s", plain)
	}
}

func TestIconsSettingAndFontDetection(t *testing.T) {
	// Detection: the font file must be a regular file in a font folder.
	tmp := t.TempDir()
	empty := filepath.Join(tmp, "empty")
	found := filepath.Join(tmp, "fonts")
	for _, d := range []string{empty, found} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if iconFontInDirs([]string{"", empty}) {
		t.Error("iconFontInDirs = true without the font, want false")
	}
	if err := os.WriteFile(filepath.Join(found, iconFontFile), []byte("font"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !iconFontInDirs([]string{empty, found}) {
		t.Error("iconFontInDirs = false with the font in a listed folder, want true")
	}
	if err := os.Remove(filepath.Join(found, iconFontFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(found, iconFontFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if iconFontInDirs([]string{found}) {
		t.Error("iconFontInDirs = true for a directory, want false")
	}

	// Font folders with subfolders, such as /usr/share/fonts/truetype, count too.
	if err := os.Remove(filepath.Join(found, iconFontFile)); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(found, "truetype", "tencode")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if iconFontInDirs([]string{found}) {
		t.Error("iconFontInDirs = true with only empty subfolders, want false")
	}
	if err := os.WriteFile(filepath.Join(nested, iconFontFile), []byte("font"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !iconFontInDirs([]string{found}) {
		t.Error("iconFontInDirs = false with the font in a subfolder, want true")
	}

	// The default Icons setting follows detection.
	saved := iconFontAvailable
	defer func() { iconFontAvailable = saved }()
	iconFontAvailable = func() bool { return false }
	if got := defaultIconMode(); got != iconModePlain {
		t.Errorf("defaultIconMode without font = %q, want plain", got)
	}
	iconFontAvailable = func() bool { return true }
	if got := defaultIconMode(); got != iconModeFont {
		t.Errorf("defaultIconMode with font = %q, want font", got)
	}

	// With the font installed, a new model starts in Icon font mode.
	dir := makePickerTree(t)
	if m := newHomeModel(uiCatalog(), dir); m.icons != iconModeFont {
		t.Errorf("new model icons = %q, want font when installed", m.icons)
	}

	// The Settings page has an Icons row: Right switches to Icon font and
	// warns while the font is missing.
	iconFontAvailable = func() bool { return false }
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressDown(m)
	pressDown(m)
	pressEnter(m)
	if m.state != stateDefaults {
		t.Fatalf("state = %v, want defaults", m.state)
	}
	for i := 0; i < defIcons; i++ {
		pressDown(m)
	}
	if m.defaultsFocus != defIcons {
		t.Fatalf("defaultsFocus = %d, want %d", m.defaultsFocus, defIcons)
	}
	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"Icons", "‹ Plain symbols ›", " 8/8 ", "T-encode Icons font"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 defaults missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "not installed") {
		t.Errorf("plain-symbol mode should not warn about the font:\n%s", plain)
	}

	pressRight(m)
	if m.icons != iconModeFont {
		t.Fatalf("Right on Icons = %q, want font", m.icons)
	}
	plain = assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"‹ Icon font ›", "Icon font is not installed"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 defaults missing %q:\n%s", want, plain)
		}
	}

	// The warning and both groups fit 64x26; the wordmark fits from 64x27
	// with the warning and the notes still on screen.
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 26})
	plain = assertScreenShape(t, m, 64, 26)
	for _, want := range []string{"╭─ Encoding ", "╭─ Appearance ", "Icon font is not installed", "These video defaults"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x26 defaults missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "██") {
		t.Errorf("64x26 defaults should not show the wordmark:\n%s", plain)
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 27})
	plain = assertScreenShape(t, m, 64, 27)
	for _, want := range []string{"██", "╭─ Encoding ", "╭─ Appearance ", "Icon font is not installed"} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x27 defaults missing %q:\n%s", want, plain)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})

	// Back on the home page the glyphs are in use; cycling back restores the
	// plain symbols.
	pressEscape(m)
	if m.state != stateHome {
		t.Fatalf("state = %v, want home", m.state)
	}
	if plain = assertScreenShape(t, m, 64, 20); !strings.Contains(plain, "▌ "+iconFontEncode+" Encode a video") {
		t.Errorf("home should use the icon font after the setting change:\n%s", plain)
	}
	pressDown(m)
	pressDown(m)
	pressEnter(m)
	for i := 0; i < defIcons; i++ {
		pressDown(m)
	}
	pressLeft(m)
	if m.icons != iconModePlain {
		t.Fatalf("Left on Icons = %q, want plain", m.icons)
	}
	pressEscape(m)
	if plain = assertScreenShape(t, m, 64, 20); !strings.Contains(plain, "▌ ▶ Encode a video") {
		t.Errorf("home should use plain symbols again:\n%s", plain)
	}

	// With the font installed, Icon font mode shows no warning and 100x32.
	iconFontAvailable = func() bool { return true }
	installed := newHomeModel(uiCatalog(), dir)
	installed.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	installed.state = stateDefaults
	installed.defaultsFocus = defIcons
	plain = plainView(installed)
	if !strings.Contains(plain, "‹ Icon font ›") || !strings.Contains(plain, "T-encode Icons font") {
		t.Errorf("installed defaults view missing icon font text:\n%s", plain)
	}
	if strings.Contains(plain, "not installed") {
		t.Errorf("installed font should not warn:\n%s", plain)
	}
}

// TestIconFontFileMatchesGlyphs ties assets/TEncodeIcons.ttf to the code
// points in icons.go. A missing font, or a font built with other code points,
// would otherwise leave every other test green while the UI shows no icons.
func TestIconFontFileMatchesGlyphs(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("assets", iconFontFile))
	if err != nil {
		t.Fatalf("read icon font: %v", err)
	}
	mapped := fontCmap(t, data)
	want := map[rune]string{
		[]rune(iconFontEncode)[0]:   "encode",
		[]rune(iconFontCut)[0]:      "cut",
		[]rune(iconFontSettings)[0]: "settings",
		[]rune(iconFontHelp)[0]:     "help",
		[]rune(iconFontQuit)[0]:     "quit",
	}
	if len(mapped) != len(want) {
		t.Errorf("icon font maps %d code points, want %d: %v", len(mapped), len(want), mapped)
	}
	for cp, name := range want {
		if !mapped[cp] {
			t.Errorf("icon font has no glyph for %s at U+%04X", name, cp)
		}
	}
}

func fontU16(data []byte, off int) int {
	return int(binary.BigEndian.Uint16(data[off:]))
}

func fontU32(data []byte, off int) uint32 {
	return binary.BigEndian.Uint32(data[off:])
}

// fontCmap returns the code points that a TrueType font maps to a glyph
// (glyph index other than 0), read from its best Unicode cmap subtable.
func fontCmap(t *testing.T, data []byte) map[rune]bool {
	t.Helper()
	if len(data) < 12 {
		t.Fatal("icon font is too short")
	}
	cmapOff := -1
	for i, n := 0, fontU16(data, 4); i < n; i++ {
		rec := 12 + 16*i
		if string(data[rec:rec+4]) == "cmap" {
			cmapOff = int(fontU32(data, rec+8))
			break
		}
	}
	if cmapOff < 0 {
		t.Fatal("icon font has no cmap table")
	}
	best, bestScore := -1, -1
	for i, n := 0, fontU16(data, cmapOff+2); i < n; i++ {
		rec := cmapOff + 4 + 8*i
		platform, encoding := fontU16(data, rec), fontU16(data, rec+2)
		sub := cmapOff + int(fontU32(data, rec+4))
		score := -1
		switch fontU16(data, sub) {
		case 12:
			if (platform == 3 && encoding == 10) || (platform == 0 && encoding >= 4) {
				score = 3
			}
		case 4:
			if (platform == 3 && encoding == 1) || (platform == 0 && encoding >= 3) {
				score = 2
			}
		}
		if score > bestScore {
			best, bestScore = sub, score
		}
	}
	if best < 0 {
		t.Fatal("icon font has no Unicode cmap subtable")
	}
	mapped := map[rune]bool{}
	switch fontU16(data, best) {
	case 12:
		for g, groups := 0, int(fontU32(data, best+12)); g < groups; g++ {
			rec := best + 16 + 12*g
			start, end := rune(fontU32(data, rec)), rune(fontU32(data, rec+4))
			gid := fontU32(data, rec+8)
			for cp := start; cp <= end; cp++ {
				if gid+uint32(cp-start) != 0 {
					mapped[cp] = true
				}
			}
		}
	case 4:
		segCount := fontU16(data, best+6) / 2
		endBase := best + 14
		startBase := endBase + 2*segCount + 2
		deltaBase := startBase + 2*segCount
		rangeBase := deltaBase + 2*segCount
		for i := 0; i < segCount; i++ {
			end := fontU16(data, endBase+2*i)
			start := fontU16(data, startBase+2*i)
			delta := fontU16(data, deltaBase+2*i)
			rangeOff := fontU16(data, rangeBase+2*i)
			if start == 0xFFFF {
				continue
			}
			for cp := start; cp <= end; cp++ {
				gid := 0
				if rangeOff == 0 {
					gid = (cp + delta) & 0xFFFF
				} else {
					addr := rangeBase + 2*i + rangeOff + 2*(cp-start)
					gid = fontU16(data, addr)
					if gid != 0 {
						gid = (gid + delta) & 0xFFFF
					}
				}
				if gid != 0 {
					mapped[rune(cp)] = true
				}
			}
		}
	}
	return mapped
}
