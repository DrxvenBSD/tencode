# T-encode

T-encode is a terminal video encoder with a full-screen interface. It uses
FFmpeg (`ffmpeg` and `ffprobe`) to encode videos and to cut them without
re-encoding.

## Features

- Encode a video to MP4, MKV, or WebM. Pick the encoder (CPU or GPU), scale,
  audio bitrate, 2-pass mode, and either a constant quality (CRF) or a goal
  file size.
- Cut a video by stream copy. The cut is fast and keeps the original quality.
  It starts at the nearest keyframe before Start, so it can include a little
  extra footage at the start.
- Pick videos with the file picker, or pass a file or folder on the command
  line.
- Change the default settings for new videos, the theme, and the home menu
  and header icons: the T-encode Icons font or plain symbols.
- Save the video defaults as presets. At the next start T-encode uses the last
  used preset; without a preset, it uses the last saved video defaults.
- Pick a theme: Tokyo Night, Catppuccin, Simple Dark, Purple, Blue, Nord, or
  Gruvbox. The colors change as you pick, before you leave the Settings page.
  T-encode saves the theme, the icon mode, the video defaults, and the
  presets for the next start.

## Requirements

- FFmpeg and `ffprobe` on `PATH`, or in the folder that holds the T-encode
  program. On Windows, T-encode also checks the current PATH from the registry
  and usual install folders such as `C:\ffmpeg\bin`.
- Go 1.26 or newer to build from source.

## Build

```sh
go build -o tencode.exe .   # Windows
go build -o tencode .       # Linux / macOS
```

## Run

```sh
tencode.exe                 # Windows: open the home menu
tencode.exe video.mp4       # Windows: start with a video
./tencode                   # Linux / macOS: open the home menu
./tencode video.mp4         # Linux / macOS: start with a video
```

Run `tencode.exe --help` (or `./tencode --help`) to see the keys, the cut
rules, and the encode defaults.

## Icons

The home menu and the screen headers use five icons: play (encode), scissors
(cut), gear (settings), question mark (help), and cross (quit). The SVG files
in `assets/` are packed into a small icon font, `assets/TEncodeIcons.ttf`
(family **T-encode Icons**, code points U+E3E4 to U+E3E8, in a Private Use
gap that Nerd Fonts leave empty). The font is monochrome: T-encode draws the
glyphs in the accent color of each screen.

Install the font to use the icons:

- Windows: copy `assets\TEncodeIcons.ttf` to
  `%LOCALAPPDATA%\Microsoft\Windows\Fonts` and add a value named
  `T-encode Icons (TrueType)` with the full font path under
  `HKCU\Software\Microsoft\Windows NT\CurrentVersion\Fonts`, or right-click
  the file and choose **Install**.
- macOS: copy it to `~/Library/Fonts`.
- Linux: copy it to `~/.local/share/fonts` and run `fc-cache -f`.

The Settings page has two groups. **Encoding** holds the video defaults:
Format, Encoder, Scale, Audio Bitrate, and 2-Pass, plus the Preset row.
**Appearance** holds Theme and Icons. The title of the active group has the
accent color; the other title is muted.

Change the icon mode under **Home → Settings → Appearance → Icons**. T-encode
saves the choice and starts with it on the next run, also when the font is
installed or removed later. On the first run, when no choice is saved,
T-encode starts with **Icon font** when it finds `TEncodeIcons.ttf` in the
usual font folders (including subfolders), and with **Plain symbols**
(`▶ ✂ ⚙ ? ✕`) when it does not. When **Icon font** is selected but the font
is missing, the Settings page shows a warning.

A terminal shows the icon font only when its font list includes it. In Windows
Terminal 1.21 or newer, give the profile a font list, for example
`"face": "Cascadia Mono, T-encode Icons"` in `settings.json`.

Rebuild the font after an SVG changes:

```sh
uv run --no-project --with fonttools python tools/build_icon_font.py
```

## Themes

T-encode starts with **Tokyo Night**, the original dark colors. Change the
theme under **Home → Settings → Appearance → Theme** with Left and Right.
The whole screen takes the new colors at once, so you can look at each theme
before you leave the row. T-encode saves the choice and starts with that
theme next time.

| Theme | Look |
| --- | --- |
| Tokyo Night | Dark navy surfaces with blue and purple accents. The default. |
| Catppuccin | Catppuccin Mocha: soft pastel accents on a deep violet-gray. |
| Simple Dark | Neutral gray, not black, with soft quiet accents. |
| Purple | Every surface has a violet tint, with a purple accent. |
| Blue | Every surface has a blue tint, with a bright blue accent. |
| Nord | Cool blue-gray surfaces with the Nord palette. |
| Gruvbox | Warm, retro browns with yellow and orange accents. |

Every theme uses the same layout and color roles. Text, hints, borders, the
wordmark, the icons, and the progress bar all follow the selected theme.

## Presets

T-encode keeps the video defaults from the Encoding rows of the Settings page
(Format, Encoder, Scale, Audio Bitrate, 2-Pass) between runs. Without a
preset, every change is saved as your custom settings and comes back at the
next start.

To keep more than one set of video defaults, save them as presets:

1. Pick the values you want on the Encoding rows of the Settings page.
2. Move to the **Preset** row and press Enter to open the Presets page.
3. Move to **▸ Save current settings as a preset…** and press Enter.
4. Type a name (up to 20 characters) and press Enter. Esc cancels.

On the Presets page, Enter on **Custom** clears the active preset and keeps
the current values, Enter on a preset applies it, and **✕ Delete preset**
removes the active preset. The delete row shows only while a preset is
active. Saving under a name that already exists (ignoring case) updates that
preset. `Custom` is a reserved name.

The Preset row on the Settings page shows the active preset, or `‹ Custom ›`.
Left and Right on that row cycle through Custom and the saved presets. Any
change to a video default makes the settings custom again, and the change is
saved for the next start.

Each preset stores the format, encoder, scale, audio bitrate, and 2-pass
flag. When a preset is applied, values that do not fit the installed FFmpeg
build are skipped: the encoder then falls back to the preferred encoder of
the format.

At startup T-encode uses the last used preset when it still exists in the
preset list. If no preset was active, it uses the last saved custom video
defaults.

## Saved settings

T-encode keeps the theme, the icon mode, the video defaults, and your presets
in a small file and loads it at the next start:

- Windows: `%APPDATA%\tencode\settings.json`
- macOS: `~/Library/Application Support/tencode/settings.json`
- Linux: `~/.config/tencode/settings.json` (or under `$XDG_CONFIG_HOME`)

The file holds these fields:

| Field | Contents |
| --- | --- |
| `theme` | The picked theme name. Absent: Tokyo Night. |
| `icons` | `font` or `plain`. Absent: the mode detected from the installed fonts. |
| `encoder` | The last video defaults: `format`, `encoder`, `scale`, `audioBitrate`, `twoPass`. |
| `preset` | The name of the active preset. Absent: the settings are custom. |
| `presets` | The named presets, each with `name` and the fields of `encoder`. |

Each row is saved when you change it, so a change on one row keeps the saved
values of the other rows, and a row you never changed keeps its first-run
behavior. Delete the settings file to start again with Tokyo Night, the icon
mode detected from the installed fonts, and the built-in video defaults. If
T-encode cannot read or write the file, the Settings page shows a warning
under the Appearance group.
