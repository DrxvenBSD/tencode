package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

const usageText = `T-encode - terminal video encoder

Usage:
  T-encode [video-file]

Run T-encode without a file name (or double-click tencode.exe) to open the
home menu. From there you can encode or cut a video, change the default
settings for new videos, or read the help. You can also drop a video file or
a folder onto tencode.exe.

Keys (home):
  Up/Down             move
  Enter               open the selected item
  q                   quit

Keys (settings):
  Up/Down             move between settings
  Left/Right          change a setting
  Enter               edit a text field, cycle an option, or start encoding
  Esc                 back to the home menu
  q                   quit

Keys (cut):
  Up/Down             move between fields
  Enter               edit a time or path, or start cutting
  Esc                 back to the home menu
  q                   quit

Keys (picker):
  Up/Down             move
  Left                go to the parent folder
  Enter or Right      open the selected folder or video
  /                   type a folder or video path
  ~                   jump to your home folder
  Esc                 back to the home menu
  q                   quit

Cut a video copies the video and audio streams without re-encoding, so it is
fast and keeps the original quality. The cut starts at the nearest keyframe
before Start, so it can include a little extra footage at the start. Times
accept seconds (90), MM:SS (1:30) or HH:MM:SS (00:01:30).
Cut output defaults to <name>_cut.<ext> in the input file's folder.

Leave Goal Size blank for constant-quality (CRF) mode.
Output defaults to <name>_tencoded.<format> in the input file's folder.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "T-encode: expected exactly one video file")
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if len(args) == 1 {
		if args[0] == "-h" || args[0] == "--help" {
			fmt.Fprint(stdout, usageText)
			return 0
		}
		if strings.HasPrefix(args[0], "-") && args[0] != "-" {
			fmt.Fprintf(stderr, "T-encode: unknown option %q\n\n", args[0])
			fmt.Fprint(stderr, usageText)
			return 2
		}
	}

	if err := checkDependencies(); err != nil {
		fmt.Fprintf(stderr, "T-encode: %v\n", err)
		pauseIfNoArgs(len(args) == 0)
		return 1
	}

	// No file name: open the home page, like double-clicking tencode.exe.
	if len(args) == 0 {
		catalog, err := loadEncoderCatalog()
		if err != nil {
			fmt.Fprintf(stderr, "T-encode: %v\n", err)
			pauseIfNoArgs(true)
			return 1
		}
		wd, _ := os.Getwd()
		exe, _ := os.Executable()
		home, _ := os.UserHomeDir()
		return runProgram(newHomeModel(catalog, pickerStartDir(wd, exe, home)), stderr, true)
	}

	absInput, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "T-encode: invalid input path: %v\n", err)
		return 1
	}
	fi, err := os.Stat(absInput)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "T-encode: input file not found: %s\n", args[0])
		} else {
			fmt.Fprintf(stderr, "T-encode: cannot open input file %s: %v\n", args[0], err)
		}
		return 1
	}

	// A folder opens the picker in that folder.
	if fi.IsDir() {
		catalog, err := loadEncoderCatalog()
		if err != nil {
			fmt.Fprintf(stderr, "T-encode: %v\n", err)
			return 1
		}
		return runProgram(newPickerModel(catalog, absInput), stderr, true)
	}
	if !fi.Mode().IsRegular() {
		fmt.Fprintf(stderr, "T-encode: %s is not a regular file\n", args[0])
		return 1
	}

	media, err := probeMedia(absInput)
	if err != nil {
		fmt.Fprintf(stderr, "T-encode: %v\n", err)
		return 1
	}
	catalog, err := loadEncoderCatalog()
	if err != nil {
		fmt.Fprintf(stderr, "T-encode: %v\n", err)
		return 1
	}

	return runProgram(newModel(media, catalog), stderr, false)
}

// pickerStartDir chooses where the picker opens when T-encode is started
// without a file name: the working folder normally, but the home folder when
// the program is started from its own folder. Explorer does that on a
// double-click, and the program folder rarely holds videos.
func pickerStartDir(wd, exe, home string) string {
	if wd == "" {
		return home
	}
	if exe != "" && home != "" && sameFilePath(filepath.Dir(exe), wd) {
		return home
	}
	return wd
}

// runProgram starts the full-screen TUI. When no video was given on the
// command line (usageOnNoTTY), a failure to open a terminal falls back to the
// plain usage message so scripts and pipes still get a useful error.
func runProgram(m *model, stderr io.Writer, usageOnNoTTY bool) int {
	p := tea.NewProgram(m)
	finalModel, err := p.Run()
	if fm, ok := finalModel.(*model); ok {
		fm.shutdown()
	}
	if err != nil && !errors.Is(err, tea.ErrInterrupted) {
		if usageOnNoTTY && isTTYOpenError(err) {
			fmt.Fprintln(stderr, "T-encode: needs an interactive terminal. Pass a video file instead: T-encode [video-file]")
			fmt.Fprintln(stderr)
			fmt.Fprint(stderr, usageText)
			return 2
		}
		fmt.Fprintf(stderr, "T-encode: %v\n", err)
		return 1
	}
	return 0
}

func isTTYOpenError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "opening TTY") || strings.Contains(msg, "open TTY")
}

// loadEncoderCatalog lists the encoders in the installed FFmpeg build and
// keeps only the GPU encoders that actually start on this machine.
func loadEncoderCatalog() (EncoderCatalog, error) {
	catalog, err := detectEncoders()
	if err != nil {
		return catalog, err
	}
	catalog = probeHardwareEncoders(catalog)
	if len(catalog.EncodersForFormat("mp4")) == 0 && len(catalog.EncodersForFormat("mkv")) == 0 && len(catalog.EncodersForFormat("webm")) == 0 {
		return catalog, errors.New("no usable video encoders found. This machine's GPU encoders could not start, and this FFmpeg build has no CPU fallback such as libx264 or libx265.")
	}
	return catalog, nil
}

// pauseIfNoArgs keeps the console window open when tencode.exe was started
// without arguments (usually a double-click) and stops with an error.
func pauseIfNoArgs(noArgs bool) {
	if !noArgs || !term.IsTerminal(os.Stdin.Fd()) {
		return
	}
	fmt.Fprintln(os.Stderr, "\nPress Enter to close.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

// checkDependencies verifies that ffmpeg and ffprobe can be found: on PATH
// or in a usual install folder (see resolveTools).
func checkDependencies() error {
	if missing := resolveTools().missing(); len(missing) > 0 {
		return dependencyError(missing)
	}
	return nil
}

func dependencyError(missing []string) error {
	return fmt.Errorf(`FFmpeg is missing: %s could not be found on PATH or in the usual install folders.

Install FFmpeg, then open a new terminal and run T-encode again:
  Windows   winget install Gyan.FFmpeg      (or: choco install ffmpeg)
  macOS     brew install ffmpeg
  Linux     sudo apt install ffmpeg         (Debian/Ubuntu)
            sudo dnf install ffmpeg         (Fedora)

Or copy ffmpeg and ffprobe (ffmpeg.exe and ffprobe.exe on Windows) into the folder that holds the T-encode program.`, strings.Join(missing, " and "))
}
