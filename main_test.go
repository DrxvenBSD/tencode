package main

import (
	"strings"
	"testing"
)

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

func TestVersionFlagAndHelpHeader(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"

	for _, arg := range []string{"--version", "-v"} {
		var out, errBuf strings.Builder
		if code := run([]string{arg}, &out, &errBuf); code != 0 {
			t.Fatalf("%s exit = %d, stderr = %q", arg, code, errBuf.String())
		}
		if got, want := out.String(), "T-encode v1.2.3\n"; got != want {
			t.Errorf("%s output = %q, want %q", arg, got, want)
		}
		if errBuf.Len() != 0 {
			t.Errorf("%s stderr = %q, want empty", arg, errBuf.String())
		}
	}

	var out, errBuf strings.Builder
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit = %d, stderr = %q", code, errBuf.String())
	}
	firstLine := strings.SplitN(out.String(), "\n", 2)[0]
	if want := "T-encode v1.2.3 - terminal video encoder"; firstLine != want {
		t.Errorf("--help header = %q, want %q", firstLine, want)
	}
	for _, want := range []string{"-h, --help", "-v, --version"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--help missing option %q:\n%s", want, out.String())
		}
	}

	// A source build without a version override reports "dev".
	version = "dev"
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--version"}, &out, &errBuf); code != 0 || out.String() != "T-encode dev\n" {
		t.Errorf("dev --version: exit = %d, out = %q, stderr = %q", code, out.String(), errBuf.String())
	}
}
