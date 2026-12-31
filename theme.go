package main

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// palette holds every color of the interface. Screens read the palette of
// their model, so a theme change recolors the whole app on the next frame.
type palette struct {
	base   color.Color // screen background
	mantle color.Color // top header and hint bar
	rowBg  color.Color // focused row and value blocks
	border color.Color // float borders
	subtle color.Color // brackets
	muted  color.Color // notes and secondary text
	dim    color.Color // hint labels
	text   color.Color // normal text
	bright color.Color // bold highlights
	cyan   color.Color
	blue   color.Color
	purple color.Color
	green  color.Color
	yellow color.Color
	orange color.Color
	red    color.Color

	// logo overrides the wordmark gradient. When logo[0] is nil, the
	// gradient blends blue into purple.
	logo [logoRows]color.Color
}

// accentKey names an accent slot. Icon styles keep the slot, not a color, so
// they follow the active theme.
type accentKey int

const (
	accentBlue accentKey = iota
	accentYellow
	accentPurple
	accentCyan
	accentGreen
	accentRed
)

// accent returns the color of an accent slot in this palette.
func (p palette) accent(k accentKey) color.Color {
	switch k {
	case accentYellow:
		return p.yellow
	case accentPurple:
		return p.purple
	case accentCyan:
		return p.cyan
	case accentGreen:
		return p.green
	case accentRed:
		return p.red
	default:
		return p.blue
	}
}

// theme is one named colorscheme.
type theme struct {
	name string
	pal  palette
}

// defaultTheme is the index of the theme T-encode starts with.
const defaultTheme = 0

// themes lists the colorschemes in the order the Theme row cycles through.
// Tokyo Night is the original look; Simple Dark keeps the same soft accents
// on neutral gray; Purple and Blue tint every surface with their color.
var themes = []theme{
	{"Tokyo Night", palette{
		base:   lipgloss.Color("#1a1b26"),
		mantle: lipgloss.Color("#16161e"),
		rowBg:  lipgloss.Color("#292e42"),
		border: lipgloss.Color("#3b4261"),
		subtle: lipgloss.Color("#414868"),
		muted:  lipgloss.Color("#565f89"),
		dim:    lipgloss.Color("#a9b1d6"),
		text:   lipgloss.Color("#c0caf5"),
		bright: lipgloss.Color("#e6ebff"),
		cyan:   lipgloss.Color("#7dcfff"),
		blue:   lipgloss.Color("#7aa2f7"),
		purple: lipgloss.Color("#bb9af7"),
		green:  lipgloss.Color("#9ece6a"),
		yellow: lipgloss.Color("#e0af68"),
		orange: lipgloss.Color("#ff9e64"),
		red:    lipgloss.Color("#f7768e"),
		logo: [logoRows]color.Color{
			lipgloss.Color("#7aa2f7"),
			lipgloss.Color("#8aa3f6"),
			lipgloss.Color("#9da1f6"),
			lipgloss.Color("#ada0f6"),
			lipgloss.Color("#bb9af7"),
		},
	}},
	{"Catppuccin", palette{
		base:   lipgloss.Color("#1e1e2e"),
		mantle: lipgloss.Color("#181825"),
		rowBg:  lipgloss.Color("#313244"),
		border: lipgloss.Color("#45475a"),
		subtle: lipgloss.Color("#585b70"),
		muted:  lipgloss.Color("#7f849c"),
		dim:    lipgloss.Color("#a6adc8"),
		text:   lipgloss.Color("#cdd6f4"),
		bright: lipgloss.Color("#f5e0dc"),
		cyan:   lipgloss.Color("#89dceb"),
		blue:   lipgloss.Color("#89b4fa"),
		purple: lipgloss.Color("#cba6f7"),
		green:  lipgloss.Color("#a6e3a1"),
		yellow: lipgloss.Color("#f9e2af"),
		orange: lipgloss.Color("#fab387"),
		red:    lipgloss.Color("#f38ba8"),
	}},
	{"Simple Dark", palette{
		base:   lipgloss.Color("#26272b"),
		mantle: lipgloss.Color("#202125"),
		rowBg:  lipgloss.Color("#34363c"),
		border: lipgloss.Color("#464952"),
		subtle: lipgloss.Color("#51545e"),
		muted:  lipgloss.Color("#7f838e"),
		dim:    lipgloss.Color("#b0b4bf"),
		text:   lipgloss.Color("#d5d7dd"),
		bright: lipgloss.Color("#f2f3f5"),
		cyan:   lipgloss.Color("#8fc9d9"),
		blue:   lipgloss.Color("#8faee6"),
		purple: lipgloss.Color("#b6a3e3"),
		green:  lipgloss.Color("#9dd09c"),
		yellow: lipgloss.Color("#e0c48c"),
		orange: lipgloss.Color("#e3a682"),
		red:    lipgloss.Color("#e3909b"),
	}},
	{"Purple", palette{
		base:   lipgloss.Color("#1b1526"),
		mantle: lipgloss.Color("#15101f"),
		rowBg:  lipgloss.Color("#2e2445"),
		border: lipgloss.Color("#443663"),
		subtle: lipgloss.Color("#4f4070"),
		muted:  lipgloss.Color("#8474ad"),
		dim:    lipgloss.Color("#b9aadc"),
		text:   lipgloss.Color("#d9cdf3"),
		bright: lipgloss.Color("#f2ecff"),
		cyan:   lipgloss.Color("#8fd3f0"),
		blue:   lipgloss.Color("#8fa2f5"),
		purple: lipgloss.Color("#c792ea"),
		green:  lipgloss.Color("#a6d99e"),
		yellow: lipgloss.Color("#f0c987"),
		orange: lipgloss.Color("#f0a574"),
		red:    lipgloss.Color("#f27c9c"),
	}},
	{"Blue", palette{
		base:   lipgloss.Color("#0f1a2c"),
		mantle: lipgloss.Color("#0b1423"),
		rowBg:  lipgloss.Color("#1c2f4c"),
		border: lipgloss.Color("#2d476c"),
		subtle: lipgloss.Color("#375684"),
		muted:  lipgloss.Color("#6f8db3"),
		dim:    lipgloss.Color("#a9bedc"),
		text:   lipgloss.Color("#cfe0f7"),
		bright: lipgloss.Color("#eff6ff"),
		cyan:   lipgloss.Color("#6fd6e8"),
		blue:   lipgloss.Color("#6cb6ff"),
		purple: lipgloss.Color("#a8abf2"),
		green:  lipgloss.Color("#8fd18b"),
		yellow: lipgloss.Color("#e8c37a"),
		orange: lipgloss.Color("#f0a26b"),
		red:    lipgloss.Color("#f07c8c"),
	}},
	{"Nord", palette{
		base:   lipgloss.Color("#2e3440"),
		mantle: lipgloss.Color("#272c36"),
		rowBg:  lipgloss.Color("#3b4252"),
		border: lipgloss.Color("#4c566a"),
		subtle: lipgloss.Color("#565f73"),
		muted:  lipgloss.Color("#7b88a1"),
		dim:    lipgloss.Color("#b4bfd3"),
		text:   lipgloss.Color("#d8dee9"),
		bright: lipgloss.Color("#eceff4"),
		cyan:   lipgloss.Color("#88c0d0"),
		blue:   lipgloss.Color("#81a1c1"),
		purple: lipgloss.Color("#b48ead"),
		green:  lipgloss.Color("#a3be8c"),
		yellow: lipgloss.Color("#ebcb8b"),
		orange: lipgloss.Color("#d08770"),
		red:    lipgloss.Color("#d7727b"), // lifted from Nord's #bf616a for focused rows
	}},
	{"Gruvbox", palette{
		base:   lipgloss.Color("#282828"),
		mantle: lipgloss.Color("#1d2021"),
		rowBg:  lipgloss.Color("#3c3836"),
		border: lipgloss.Color("#504945"),
		subtle: lipgloss.Color("#5b534c"),
		muted:  lipgloss.Color("#928374"),
		dim:    lipgloss.Color("#c9b99a"),
		text:   lipgloss.Color("#ebdbb2"),
		bright: lipgloss.Color("#fbf1c7"),
		cyan:   lipgloss.Color("#8ec07c"),
		blue:   lipgloss.Color("#83a598"),
		purple: lipgloss.Color("#d3869b"),
		green:  lipgloss.Color("#b8bb26"),
		yellow: lipgloss.Color("#fabd2f"),
		orange: lipgloss.Color("#fe8019"),
		red:    lipgloss.Color("#fb4934"),
	}},
}

// setTheme selects the theme at idx, wrapping around the list.
func (m *model) setTheme(idx int) {
	n := len(themes)
	m.theme = ((idx % n) + n) % n
}

// pal returns the palette of the active theme. The theme index is the only
// stored state, so the Theme row label and the colors cannot disagree.
func (m *model) pal() palette {
	return themes[m.theme].pal
}

// themeIndex returns the index of the theme with the given name.
func themeIndex(name string) (int, bool) {
	for i, th := range themes {
		if th.name == name {
			return i, true
		}
	}
	return 0, false
}

// logoRowColors returns the wordmark gradient of this palette.
func (p palette) logoRowColors() [logoRows]color.Color {
	if p.logo[0] != nil {
		return p.logo
	}
	return logoGradient(p.blue, p.purple)
}

// logoGradient blends from into to across logoRows steps.
func logoGradient(from, to color.Color) [logoRows]color.Color {
	fr, fg, fb, _ := from.RGBA()
	tr, tg, tb, _ := to.RGBA()
	var out [logoRows]color.Color
	for i := range out {
		t := float64(i) / float64(logoRows-1)
		r := uint32(float64(fr) + (float64(tr)-float64(fr))*t)
		g := uint32(float64(fg) + (float64(tg)-float64(fg))*t)
		b := uint32(float64(fb) + (float64(tb)-float64(fb))*t)
		out[i] = lipgloss.Color(rgbHex(r>>8, g>>8, b>>8))
	}
	return out
}

// rgbHex formats 8-bit red, green and blue values as #rrggbb.
func rgbHex(r, g, b uint32) string {
	const digits = "0123456789abcdef"
	buf := [7]byte{'#'}
	for i, v := range [3]uint32{r, g, b} {
		buf[1+2*i] = digits[(v>>4)&0xf]
		buf[2+2*i] = digits[v&0xf]
	}
	return string(buf[:])
}
