package main

import (
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// relLuminance returns the relative luminance of a color (WCAG 2.x).
func relLuminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		x := float64(v) / 65535
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// contrastRatio returns the WCAG contrast ratio of two colors.
func contrastRatio(a, b color.Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestThemePalettes(t *testing.T) {
	// Every theme has a full palette that reads well: light text on a dark
	// surface, quieter notes, distinct accents, and a blue-to-purple wordmark.
	if len(themes) < 4 {
		t.Fatalf("themes = %d, want the default and the requested looks", len(themes))
	}
	if themes[defaultTheme].name != "Tokyo Night" {
		t.Errorf("defaultTheme = %q, want Tokyo Night", themes[defaultTheme].name)
	}
	seen := map[string]bool{}
	for _, th := range themes {
		if th.name == "" || seen[th.name] {
			t.Errorf("theme name %q is empty or repeated", th.name)
		}
		seen[th.name] = true
		p := th.pal
		for _, c := range []struct {
			role string
			c    color.Color
		}{
			{"base", p.base}, {"mantle", p.mantle}, {"rowBg", p.rowBg}, {"border", p.border},
			{"subtle", p.subtle}, {"muted", p.muted}, {"dim", p.dim}, {"text", p.text},
			{"bright", p.bright}, {"cyan", p.cyan}, {"blue", p.blue}, {"purple", p.purple},
			{"green", p.green}, {"yellow", p.yellow}, {"orange", p.orange}, {"red", p.red},
		} {
			if c.c == nil {
				t.Fatalf("%s: palette color %s is nil", th.name, c.role)
			}
		}

		// Surfaces: the header bar sits darker than the screen, focused rows
		// lighter than the screen.
		if relLuminance(p.mantle) >= relLuminance(p.base) {
			t.Errorf("%s: mantle should be darker than base", th.name)
		}
		if relLuminance(p.rowBg) <= relLuminance(p.base) {
			t.Errorf("%s: focused row should be lighter than base", th.name)
		}

		// Text levels from bright highlights down to muted notes. Muted is
		// the quietest level; Tokyo Night keeps its original muted tone.
		cText := contrastRatio(p.text, p.base)
		cBright := contrastRatio(p.bright, p.base)
		cDim := contrastRatio(p.dim, p.base)
		cMuted := contrastRatio(p.muted, p.base)
		if cText < 7 {
			t.Errorf("%s: text contrast on base = %.2f, want at least 7", th.name, cText)
		}
		if cBright < 10 || cBright <= cText {
			t.Errorf("%s: bright contrast on base = %.2f (text %.2f), want at least 10 and above text", th.name, cBright, cText)
		}
		if cDim < 4.5 || cDim >= cText {
			t.Errorf("%s: dim contrast on base = %.2f (text %.2f), want at least 4.5 and below text", th.name, cDim, cText)
		}
		if cMuted < 2.5 || cMuted >= cDim {
			t.Errorf("%s: muted contrast on base = %.2f (dim %.2f), want at least 2.5 and below dim", th.name, cMuted, cDim)
		}

		// A focused row puts bright text on the row background.
		if c := contrastRatio(p.text, p.rowBg); c < 7 {
			t.Errorf("%s: text contrast on a focused row = %.2f, want at least 7", th.name, c)
		}
		if contrastRatio(p.bright, p.rowBg) <= contrastRatio(p.text, p.rowBg) {
			t.Errorf("%s: bright should stand out more than text on a focused row", th.name)
		}

		// Accents stay readable as text, icons and status marks on the screen,
		// the header bar and focused rows, and each accent role has its own
		// color.
		accents := []struct {
			name string
			c    color.Color
		}{
			{"cyan", p.cyan}, {"blue", p.blue}, {"purple", p.purple}, {"green", p.green},
			{"yellow", p.yellow}, {"orange", p.orange}, {"red", p.red},
		}
		backs := []struct {
			name string
			c    color.Color
		}{
			{"base", p.base}, {"mantle", p.mantle}, {"focused row", p.rowBg},
		}
		for i, a := range accents {
			for _, bg := range backs {
				if c := contrastRatio(a.c, bg.c); c < 3 {
					t.Errorf("%s: %s accent contrast on %s = %.2f, want at least 3", th.name, a.name, bg.name, c)
				}
			}
			for _, b := range accents[:i] {
				if sameColor(a.c, b.c) {
					t.Errorf("%s: %s and %s accents are the same color", th.name, a.name, b.name)
				}
			}
		}
		if !sameColor(p.accent(accentBlue), p.blue) || !sameColor(p.accent(accentYellow), p.yellow) ||
			!sameColor(p.accent(accentPurple), p.purple) || !sameColor(p.accent(accentCyan), p.cyan) ||
			!sameColor(p.accent(accentGreen), p.green) || !sameColor(p.accent(accentRed), p.red) {
			t.Errorf("%s: accent slots do not resolve to the palette accents", th.name)
		}

		// The wordmark gradient starts at blue and ends at purple.
		logo := p.logoRowColors()
		if !sameColor(logo[0], p.blue) || !sameColor(logo[logoRows-1], p.purple) {
			t.Errorf("%s: wordmark gradient should run from blue to purple", th.name)
		}
	}
}

func TestThemeSettingSwitchesPalette(t *testing.T) {
	dir := t.TempDir()
	m := newHomeModel(uiCatalog(), dir)
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	if m.theme != defaultTheme || m.pal() != themes[defaultTheme].pal {
		t.Fatalf("new model theme = %d, want %d", m.theme, defaultTheme)
	}
	pressDown(m)
	pressDown(m)
	pressEnter(m)
	if m.state != stateDefaults {
		t.Fatalf("state = %v, want defaults", m.state)
	}

	// Theme sits in the Appearance group, just before Icons.
	for i := 0; i < defTheme; i++ {
		pressDown(m)
	}
	if m.defaultsFocus != defTheme {
		t.Fatalf("defaultsFocus = %d, want %d", m.defaultsFocus, defTheme)
	}
	plain := assertScreenShape(t, m, 64, 20)
	for _, want := range []string{"▌ Theme", "‹ Tokyo Night ›", " 7/8 "} {
		if !strings.Contains(plain, want) {
			t.Errorf("64x20 Theme row missing %q:\n%s", want, plain)
		}
	}
	icons := m.icons
	defaults := m.defaults

	// Right steps through every theme and wraps to Tokyo Night. The whole
	// page keeps its layout, the row shows the theme name, and the Settings
	// accent comes from the new palette.
	for step := 1; step <= len(themes); step++ {
		want := step % len(themes)
		pressRight(m)
		if m.theme != want {
			t.Fatalf("after %d Right presses theme = %d, want %d", step, m.theme, want)
		}
		if m.pal() != themes[want].pal {
			t.Errorf("theme %q: model palette does not match the theme table", themes[want].name)
		}
		if got := m.accent(); !sameColor(got, themes[want].pal.purple) {
			t.Errorf("theme %q: Settings accent = %v, want the palette purple", themes[want].name, got)
		}
		plain = assertScreenShape(t, m, 64, 20)
		if !strings.Contains(plain, "‹ "+themes[want].name+" ›") {
			t.Errorf("theme %q: row should show the theme name:\n%s", themes[want].name, plain)
		}
		if m.icons != icons || m.defaults != defaults {
			t.Errorf("theme %q: changing the theme must not change icons or video defaults", themes[want].name)
		}
	}

	// Left wraps the other way: from Tokyo Night to the last theme.
	pressLeft(m)
	if m.theme != len(themes)-1 {
		t.Errorf("Left from Tokyo Night: theme = %d, want %d", m.theme, len(themes)-1)
	}
	// Icons follows Theme in the Appearance group.
	pressDown(m)
	if m.defaultsFocus != defIcons {
		t.Fatalf("Down from Theme: defaultsFocus = %d, want %d", m.defaultsFocus, defIcons)
	}

	// The choice stays after leaving the page: the home screen uses the new
	// palette for its accent and the menu describes the themes.
	pressDown(m) // wraps back to Format
	pressEscape(m)
	if m.state != stateHome {
		t.Fatalf("state = %v, want home", m.state)
	}
	last := themes[len(themes)-1].pal
	if got := m.accent(); !sameColor(got, last.blue) {
		t.Errorf("home accent after theme change = %v, want the palette blue", got)
	}
	plain = assertScreenShape(t, m, 64, 20)
	if !strings.Contains(plain, "themes, icons and video defaults") {
		t.Errorf("home menu should describe the themes:\n%s", plain)
	}

	// Every theme renders the home and Settings pages at 64x20 and 100x32.
	settings := newHomeModel(uiCatalog(), dir)
	settings.state = stateDefaults
	for i, th := range themes {
		m.setTheme(i)
		settings.setTheme(i)
		if m.theme != i || m.pal() != th.pal {
			t.Fatalf("setTheme(%d): theme = %d, palette mismatch", i, m.theme)
		}
		for _, size := range []struct{ w, h int }{{64, 20}, {100, 32}} {
			m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
			settings.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
			assertScreenShape(t, m, size.w, size.h)
			assertScreenShape(t, settings, size.w, size.h)
		}
	}
	// Negative indices wrap and the default index comes back to Tokyo Night.
	m.setTheme(-1)
	if m.theme != len(themes)-1 {
		t.Errorf("setTheme(-1) = %d, want %d", m.theme, len(themes)-1)
	}
	m.setTheme(defaultTheme)
	if m.theme != defaultTheme || m.pal() != themes[defaultTheme].pal {
		t.Errorf("setTheme(defaultTheme) = %d, want %d", m.theme, defaultTheme)
	}
}

// TestThemeReachesInteractiveScreens checks that a theme other than the
// default reaches the text inputs, the picker, the progress bar, the cut form
// and the status accents, not only the Settings page.
func TestThemeReachesInteractiveScreens(t *testing.T) {
	dir := makePickerTree(t)
	pick := len(themes) - 1 // Gruvbox
	pal := themes[pick].pal

	// Encode form: the Goal Size editor uses the palette colors.
	enc, _ := newUIModel(t)
	enc.setTheme(pick)
	enc.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	enc.focus = rowGoal
	pressEnter(enc)
	if !enc.editing {
		t.Fatal("Enter on Goal Size should start editing")
	}
	styles := enc.goalInput.Styles()
	if got := styles.Cursor.Color; !sameColor(got, pal.blue) {
		t.Errorf("encode edit cursor = %v, want the palette blue", got)
	}
	if got := styles.Focused.Text.GetForeground(); !sameColor(got, pal.bright) {
		t.Errorf("encode edit text = %v, want the palette bright", got)
	}
	if got := styles.Focused.Placeholder.GetForeground(); !sameColor(got, pal.muted) {
		t.Errorf("encode edit placeholder = %v, want the palette muted", got)
	}
	if got := styles.Focused.Prompt.GetForeground(); !sameColor(got, pal.cyan) {
		t.Errorf("encode edit prompt = %v, want the palette cyan", got)
	}
	if got := styles.Blurred.Text.GetForeground(); !sameColor(got, pal.text) {
		t.Errorf("blurred edit text = %v, want the palette text", got)
	}
	pressEscape(enc)

	// Overlay, working, complete and failed accents keep their roles in the
	// new palette.
	enc.confirmOverwrite = true
	if got := enc.accent(); !sameColor(got, pal.yellow) {
		t.Errorf("confirm accent = %v, want the palette yellow", got)
	}
	enc.confirmOverwrite = false
	enc.state = stateEncoding
	enc.job = jobEncode
	if got := enc.accent(); !sameColor(got, pal.blue) {
		t.Errorf("encoding accent = %v, want the palette blue", got)
	}
	enc.progressBar()
	if !sameColor(enc.progress.FullColor, pal.blue) || !sameColor(enc.progress.EmptyColor, pal.border) {
		t.Errorf("progress bar colors = %v on %v, want the palette blue on border", enc.progress.FullColor, enc.progress.EmptyColor)
	}
	if got := enc.progress.PercentageStyle.GetForeground(); !sameColor(got, pal.blue) {
		t.Errorf("progress percentage = %v, want the palette blue", got)
	}
	enc.state = stateComplete
	if got := enc.accent(); !sameColor(got, pal.green) {
		t.Errorf("complete accent = %v, want the palette green", got)
	}
	enc.state = stateFailed
	if got := enc.accent(); !sameColor(got, pal.red) {
		t.Errorf("failed accent = %v, want the palette red", got)
	}

	// Picker: the path field and its cursor follow the theme.
	home := newHomeModel(uiCatalog(), dir)
	home.setTheme(pick)
	home.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	pressEnter(home) // Encode a video opens the picker
	if home.picker == nil {
		t.Fatal("Enter on Encode a video should open the picker")
	}
	if got := home.picker.pathInput.Styles().Cursor.Color; !sameColor(got, pal.blue) {
		t.Errorf("picker cursor = %v, want the palette blue", got)
	}
	pressRune(home, '/')
	if !home.picker.editing {
		t.Fatal("/ should open the picker path field")
	}
	ps := home.picker.pathInput.Styles()
	if got := ps.Cursor.Color; !sameColor(got, pal.blue) {
		t.Errorf("picker path cursor = %v, want the palette blue", got)
	}
	if got := ps.Focused.Text.GetForeground(); !sameColor(got, pal.bright) {
		t.Errorf("picker path text = %v, want the palette bright", got)
	}
	if got := ps.Focused.Placeholder.GetForeground(); !sameColor(got, pal.muted) {
		t.Errorf("picker path placeholder = %v, want the palette muted", got)
	}
	pressEscape(home) // leave path edit, keep the picker open

	// Presets page: the preset name field follows the theme, with the purple
	// accent of the settings screens.
	presets := newHomeModel(uiCatalog(), dir)
	presets.setTheme(pick)
	presets.Update(tea.WindowSizeMsg{Width: 64, Height: 20})
	presets.state = stateDefaults
	presets.defaultsFocus = defPreset
	pressEnter(presets)
	pressDown(presets) // Save row
	pressEnter(presets)
	if !presets.presetEditing {
		t.Fatal("Enter on the save row should open the preset name field")
	}
	ns := presets.presetInput.Styles()
	if got := ns.Cursor.Color; !sameColor(got, pal.purple) {
		t.Errorf("preset name cursor = %v, want the palette purple", got)
	}
	if got := ns.Focused.Text.GetForeground(); !sameColor(got, pal.bright) {
		t.Errorf("preset name text = %v, want the palette bright", got)
	}
	if got := ns.Focused.Placeholder.GetForeground(); !sameColor(got, pal.muted) {
		t.Errorf("preset name placeholder = %v, want the palette muted", got)
	}

	// Cut form: yellow accent, cut inputs styled from the same palette.
	cut := newHomeModel(uiCatalog(), dir)
	cut.setTheme(pick)
	cut.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	pressDown(cut)
	pressEnter(cut)
	if cut.picker == nil || !cut.pickForCut {
		t.Fatal("Cut a video should open the cut picker")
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
	pressEnter(cut) // focus is on Start
	if !cut.cutEditing || cut.cutEditRow != cutRowStart {
		t.Fatal("Enter on Start should start editing")
	}
	cs := cut.cutStartInput.Styles()
	if got := cs.Cursor.Color; !sameColor(got, pal.yellow) {
		t.Errorf("cut edit cursor = %v, want the palette yellow", got)
	}
	if got := cs.Focused.Text.GetForeground(); !sameColor(got, pal.bright) {
		t.Errorf("cut edit text = %v, want the palette bright", got)
	}
	if got := cs.Focused.Placeholder.GetForeground(); !sameColor(got, pal.muted) {
		t.Errorf("cut edit placeholder = %v, want the palette muted", got)
	}
	if got := cut.accent(); !sameColor(got, pal.yellow) {
		t.Errorf("cut accent = %v, want the palette yellow", got)
	}
	plain := assertScreenShape(t, cut, 100, 32)
	for _, want := range []string{"╭─ Cut ", "▌ Start", " 1/4 ", "[enter] save"} {
		if !strings.Contains(plain, want) {
			t.Errorf("cut screen in the Gruvbox theme missing %q:\n%s", want, plain)
		}
	}
}
