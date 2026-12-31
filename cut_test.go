package main

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCutTime(t *testing.T) {
	valid := map[string]float64{
		"0":          0,
		"90":         90,
		"90.5":       90.5,
		"1:30":       90,
		"01:30":      90,
		"1:30.5":     90.5,
		"90:00":      5400,
		"00:01:30":   90,
		"1:02:03":    3723,
		"1:02:03.25": 3723.25,
	}
	for in, want := range valid {
		got, err := parseCutTime(in)
		if err != nil || math.Abs(got-want) > 1e-6 {
			t.Errorf("parseCutTime(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "-5", "1:-2", "1:60", "1:2:60", "1:2:3:4", "1::2", ":30", "30:", "1.5:30", "NaN", "Inf", "1:30x"} {
		if got, err := parseCutTime(in); err == nil {
			t.Errorf("parseCutTime(%q) = %v, want error", in, got)
		}
	}
}

func TestParseCutRange(t *testing.T) {
	// Blank fields fall back to the start and end of the video.
	start, end, err := parseCutRange("", "", 60)
	if err != nil || start != 0 || end != 60 {
		t.Errorf("blank range = %v..%v, %v; want 0..60", start, end, err)
	}
	start, end, err = parseCutRange("2", "", 60)
	if err != nil || start != 2 || end != 60 {
		t.Errorf("start only = %v..%v, %v; want 2..60", start, end, err)
	}
	start, end, err = parseCutRange("", "8", 60)
	if err != nil || start != 0 || end != 8 {
		t.Errorf("end only = %v..%v, %v; want 0..8", start, end, err)
	}
	start, end, err = parseCutRange("1:30", "2:00", 3*60)
	if err != nil || start != 90 || end != 120 {
		t.Errorf("MM:SS range = %v..%v, %v; want 90..120", start, end, err)
	}
	// End may equal the exact probed duration.
	if _, _, err := parseCutRange("2", "60", 60); err != nil {
		t.Errorf("end at duration should be valid: %v", err)
	}

	cases := []struct {
		name, start, end string
		want             string
	}{
		{"bad start", "abc", "", "Start must be a time like 90, 1:30, or 00:01:30."},
		{"bad end", "", "abc", "End must be a time like 90, 1:30, or 00:01:30."},
		{"start at end of video", "60", "", "Start must be before the end of the video (00:01:00)."},
		{"start past duration", "70", "", "Start must be before the end of the video (00:01:00)."},
		{"end past duration", "2", "61", "End is past the end of the video (00:01:00)."},
		{"start after end", "10", "5", "Start must be before End."},
		{"start equals end", "5", "5", "Start must be before End."},
	}
	for _, tc := range cases {
		_, _, err := parseCutRange(tc.start, tc.end, 60)
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestMakeCutPlanAndArgs(t *testing.T) {
	cfg := CutConfig{
		InputPath:      filepath.Join("in", "clip.mov"),
		OutputPath:     filepath.Join("out", "clip_cut.mov"),
		Start:          2,
		End:            8,
		SourceDuration: 60,
		VideoCodec:     "h264",
	}
	plan, err := MakeCutPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Config.ClipLength != 6 {
		t.Errorf("clip length = %v, want 6", plan.Config.ClipLength)
	}
	args := plan.Args()
	for _, want := range [][2]string{
		{"-ss", "2.000"},
		{"-t", "6.000"},
		{"-i", cfg.InputPath},
		{"-map", "0:v:0"},
		{"-map", "0:a:0?"},
		{"-c", "copy"},
		{"-avoid_negative_ts", "make_zero"},
	} {
		if !hasAdjacent(args, want[0], want[1]) {
			t.Errorf("args missing %q %q: %v", want[0], want[1], args)
		}
	}
	// -ss must come before -i (fast input seek) and -t after it.
	ssIdx, iIdx, tIdx := -1, -1, -1
	for i, a := range args {
		switch a {
		case "-ss":
			ssIdx = i
		case "-i":
			iIdx = i
		case "-t":
			tIdx = i
		}
	}
	if !(ssIdx < iIdx && iIdx < tIdx) {
		t.Errorf("argument order wrong: -ss=%d -i=%d -t=%d in %v", ssIdx, iIdx, tIdx, args)
	}
	if args[len(args)-1] != cfg.OutputPath {
		t.Errorf("output path must be last, got %q", args[len(args)-1])
	}
	// No re-encode flags and no scaling.
	for _, flag := range []string{"-c:v", "-c:a", "-vf", "-b:v", "-crf"} {
		if hasFlag(args, flag) {
			t.Errorf("cut args must not contain %q: %v", flag, args)
		}
	}

	// HEVC copied into MP4 needs the hvc1 tag; Matroska must not get it.
	hevc := cfg
	hevc.OutputPath = filepath.Join("out", "clip_cut.mp4")
	hevc.VideoCodec = "hevc"
	if p, err := MakeCutPlan(hevc); err != nil || !hasAdjacent(p.Args(), "-tag:v", "hvc1") {
		t.Errorf("hevc mp4 cut should add hvc1 tag: err=%v args=%v", err, p.Args())
	}
	hevcMkv := hevc
	hevcMkv.OutputPath = filepath.Join("out", "clip_cut.mkv")
	if p, err := MakeCutPlan(hevcMkv); err != nil || hasFlag(p.Args(), "-tag:v") {
		t.Errorf("mkv cut must not add hvc1 tag: err=%v args=%v", err, p.Args())
	}

	// Validation errors.
	cases := []struct {
		name   string
		mutate func(*CutConfig)
		want   string
	}{
		{"missing input", func(c *CutConfig) { c.InputPath = " " }, "no input video"},
		{"empty output", func(c *CutConfig) { c.OutputPath = " " }, "cannot be empty"},
		{"output folder", func(c *CutConfig) { c.OutputPath = filepath.Join("out", "dir") + string(filepath.Separator) }, "file name"},
		{"no extension", func(c *CutConfig) { c.OutputPath = filepath.Join("out", "clip") }, "video file extension"},
		{"unknown extension", func(c *CutConfig) { c.OutputPath = filepath.Join("out", "clip.xyz") }, "video file extension"},
		{"unknown duration", func(c *CutConfig) { c.SourceDuration = 0 }, "duration is unknown"},
		{"negative start", func(c *CutConfig) { c.Start = -1 }, "at or after 0"},
		{"start at duration", func(c *CutConfig) { c.Start = 60 }, "before the end of the video"},
		{"end past duration", func(c *CutConfig) { c.End = 61 }, "past the end of the video"},
		{"start equals end", func(c *CutConfig) { c.End = c.Start }, "Start must be before End"},
		{"end before start", func(c *CutConfig) { c.End = 1 }, "Start must be before End"},
	}
	for _, tc := range cases {
		c := cfg
		tc.mutate(&c)
		if _, err := MakeCutPlan(c); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want substring %q", tc.name, err, tc.want)
		}
	}
}

func TestCutOutputHelpers(t *testing.T) {
	cases := []struct{ in, want string }{
		{filepath.Join("videos", "clip.mp4"), filepath.Join("videos", "clip_cut.mp4")},
		{filepath.Join("videos", "My Video.MOV"), filepath.Join("videos", "My Video_cut.mov")},
		{filepath.Join("videos", "movie.mkv"), filepath.Join("videos", "movie_cut.mkv")},
		{filepath.Join("videos", "noext"), filepath.Join("videos", "noext_cut.mp4")},
	}
	for _, tc := range cases {
		if got := autoCutOutputPath(tc.in); got != tc.want {
			t.Errorf("autoCutOutputPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	norm := []struct{ path, srcExt, want string }{
		{"clip", ".mov", "clip.mov"},
		{"clip.mp4", ".mov", "clip.mp4"},
		{"clip.MKV", ".mov", "clip.MKV"},
		{"clip.v2", ".mkv", "clip.v2.mkv"},
		{"clip.", ".webm", "clip.webm"},
		{"", ".mov", ""},
		{"clip", "", "clip.mp4"},
	}
	for _, tc := range norm {
		if got := normalizeCutOutputExt(tc.path, tc.srcExt); got != tc.want {
			t.Errorf("normalizeCutOutputExt(%q, %q) = %q, want %q", tc.path, tc.srcExt, got, tc.want)
		}
	}
}

// makeCutSource writes a 6 second test clip whose keyframes are one second
// apart, so a stream-copy cut has a predictable keyframe before Start.
func makeCutSource(t *testing.T, dir string, seconds int) string {
	t.Helper()
	in := filepath.Join(dir, "source.mp4")
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=30:duration=" + itoa(seconds),
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=" + itoa(seconds),
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-keyint_min", "30", "-sc_threshold", "0", "-crf", "30",
		"-c:a", "aac", "-b:a", "96k", "-shortest", in,
	}
	cmd := exec.Command(ffmpegBinary(), args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("could not generate a sample video with this ffmpeg build: %v\n%s", err, out)
	}
	return in
}

func TestExecuteCutStreamCopy(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeCutSource(t, dir, 6)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "cut_out.mp4")
	plan, err := MakeCutPlan(CutConfig{
		InputPath:      in,
		OutputPath:     out,
		Start:          1.5,
		End:            4.5,
		SourceDuration: info.Duration,
		VideoCodec:     info.VideoCodec,
	})
	if err != nil {
		t.Fatal(err)
	}

	var events []EncodeProgress
	res := ExecuteCut(context.Background(), plan, func(p EncodeProgress) { events = append(events, p) })
	if !res.Success {
		t.Fatalf("cut failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	if res.Canceled || res.CleanupErr != nil {
		t.Errorf("unexpected cut result flags: %+v", res)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != res.OutputSize || res.OutputSize <= 0 {
		t.Errorf("result size %d does not match file size %d", res.OutputSize, fi.Size())
	}
	if res.OutputSize >= info.SizeBytes {
		t.Errorf("cut output %d bytes should be smaller than the %d byte source", res.OutputSize, info.SizeBytes)
	}

	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of cut output failed: %v", err)
	}
	if outInfo.VideoCodec != "h264" || outInfo.AudioCodec != "aac" || !outInfo.HasAudio {
		t.Errorf("unexpected cut streams: video=%s audio=%s hasAudio=%v", outInfo.VideoCodec, outInfo.AudioCodec, outInfo.HasAudio)
	}
	if outInfo.Width != info.Width || outInfo.Height != info.Height {
		t.Errorf("cut changed resolution to %dx%d, want %dx%d", outInfo.Width, outInfo.Height, info.Width, info.Height)
	}
	// The source has keyframes every second. Copying from 1.5 to 4.5 starts at
	// the keyframe at 1.0 and ends at 4.5, so the clip is about 3.5 s long.
	if outInfo.Duration < 3.2 || outInfo.Duration > 3.9 {
		t.Errorf("cut duration = %.3f s, want about 3.5 s (keyframe at 1.0 to End 4.5)", outInfo.Duration)
	}
	// The result reports the real file length, not the requested clip length.
	if res.OutputDuration <= 0 || math.Abs(res.OutputDuration-outInfo.Duration) > 0.05 {
		t.Errorf("result OutputDuration = %.3f, want about the probed %.3f", res.OutputDuration, outInfo.Duration)
	}
	if math.Abs(res.OutputDuration-plan.Config.ClipLength) < 0.2 {
		t.Errorf("result OutputDuration = %.3f should differ from the requested %.3f s clip", res.OutputDuration, plan.Config.ClipLength)
	}

	if len(events) == 0 {
		t.Fatal("expected progress events")
	}
	lastFraction := -1.0
	for _, ev := range events {
		if ev.Fraction < lastFraction-1e-9 {
			t.Errorf("progress went backwards: %v after %v", ev.Fraction, lastFraction)
		}
		lastFraction = ev.Fraction
	}
	final := events[len(events)-1]
	if final.Fraction != 1 || !final.PassComplete || final.Pass != 1 || final.Passes != 1 {
		t.Errorf("final progress event = %+v, want fraction 1 and pass complete", final)
	}
}

func TestExecuteCutSilentSource(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "silent.mp4")
	cmd := exec.Command(ffmpegBinary(),
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=160x120:rate=25:duration=4",
		"-an", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-keyint_min", "25", "-sc_threshold", "0", "-crf", "30", "-pix_fmt", "yuv420p", in)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("could not generate a silent sample video with this ffmpeg build: %v\n%s", err, out)
	}
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	if info.HasAudio {
		t.Fatal("test source should have no audio stream")
	}
	out := filepath.Join(dir, "silent_cut.mp4")
	plan, err := MakeCutPlan(CutConfig{
		InputPath:      in,
		OutputPath:     out,
		Start:          1,
		End:            3,
		SourceDuration: info.Duration,
		VideoCodec:     info.VideoCodec,
	})
	if err != nil {
		t.Fatal(err)
	}
	var last EncodeProgress
	res := ExecuteCut(context.Background(), plan, func(p EncodeProgress) { last = p })
	if !res.Success {
		t.Fatalf("silent cut failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatal(err)
	}
	if outInfo.HasAudio || outInfo.VideoCodec != "h264" {
		t.Errorf("silent cut output: audio=%v codec=%s, want video only h264", outInfo.HasAudio, outInfo.VideoCodec)
	}
	if outInfo.Duration < 2.0 || outInfo.Duration > 3.1 {
		t.Errorf("silent cut duration = %.3f s, want about 2 s", outInfo.Duration)
	}
	if res.OutputDuration <= 0 || math.Abs(res.OutputDuration-outInfo.Duration) > 0.05 {
		t.Errorf("result OutputDuration = %.3f, want about the probed %.3f", res.OutputDuration, outInfo.Duration)
	}
	if last.Fraction != 1 || !last.PassComplete {
		t.Errorf("final progress = %+v, want fraction 1 and pass complete", last)
	}
}

func TestExecuteCutFailureAndCancel(t *testing.T) {
	requireFFmpeg(t)

	t.Run("ffmpeg failure removes partial output", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "missing_out.mp4")
		plan, err := MakeCutPlan(CutConfig{
			InputPath:      filepath.Join(dir, "missing.mp4"),
			OutputPath:     out,
			Start:          0,
			End:            2,
			SourceDuration: 6,
		})
		if err != nil {
			t.Fatal(err)
		}
		res := ExecuteCut(context.Background(), plan, nil)
		if res.Success || res.Canceled {
			t.Fatalf("cut of a missing input must fail: %+v", res)
		}
		if res.Err == nil || !strings.Contains(res.Err.Error(), "could not finish the cut") {
			t.Errorf("unexpected error: %v", res.Err)
		}
		if strings.TrimSpace(res.Detail) == "" {
			t.Error("failed cut should keep ffmpeg output as detail")
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("failed cut must not leave an output file: %v", err)
		}
	})

	t.Run("canceled context marks result canceled", func(t *testing.T) {
		dir := t.TempDir()
		in := makeCutSource(t, dir, 6)
		info, err := probeMedia(in)
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "canceled_out.mp4")
		plan, err := MakeCutPlan(CutConfig{
			InputPath:      in,
			OutputPath:     out,
			Start:          0,
			End:            2,
			SourceDuration: info.Duration,
			VideoCodec:     info.VideoCodec,
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		res := ExecuteCut(ctx, plan, nil)
		if res.Success || !res.Canceled {
			t.Fatalf("cut with canceled context should be canceled: %+v", res)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("canceled cut must not leave an output file: %v", err)
		}
	})
}
