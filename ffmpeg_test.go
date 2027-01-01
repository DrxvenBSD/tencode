package main

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func allTestEncoders() map[string]bool {
	m := make(map[string]bool)
	for _, enc := range knownEncoders {
		m[enc.Name] = true
	}
	m["aac"] = true
	m["libopus"] = true
	m["libvorbis"] = true
	return m
}

func baseTestConfig() EncodeConfig {
	return EncodeConfig{
		InputPath:    filepath.Join("in", "clip.mov"),
		OutputPath:   filepath.Join("out", "clip_tencoded.mp4"),
		Format:       "mp4",
		Encoder:      "libx264",
		GoalMB:       18,
		Scale:        "original",
		AudioBitrate: "128k",
		TwoPass:      true,
		Duration:     60,
		HasAudio:     true,
	}
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func argValue(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func hasAdjacent(args []string, a, b string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == a && args[i+1] == b {
			return true
		}
	}
	return false
}

func TestCalculateBitrate(t *testing.T) {
	// 18 MB for 60 s with 128 kbps audio:
	// total = 18*8192/60 = 2457.6, raw video = 2329.6, with 5% margin = 2213.12 -> 2213.
	got := CalculateBitrate(18, 60, 128)
	if !got.HasGoal || got.Clamped || got.Warning != "" {
		t.Fatalf("unexpected plan flags: %+v", got)
	}
	if math.Abs(got.TotalKbps-2457.6) > 1e-6 {
		t.Errorf("total = %v, want 2457.6", got.TotalKbps)
	}
	if math.Abs(got.RawVideoKbps-2329.6) > 1e-6 {
		t.Errorf("raw video = %v, want 2329.6", got.RawVideoKbps)
	}
	if got.VideoKbps != 2213 {
		t.Errorf("video = %d, want 2213", got.VideoKbps)
	}

	// WhatsApp-document style target with one hour of video.
	got = CalculateBitrate(1900, 3600, 128)
	want := int(math.Round((1900*8192.0/3600.0 - 128) * 0.95))
	if got.VideoKbps != want {
		t.Errorf("1900 MB / 3600 s: video = %d, want %d", got.VideoKbps, want)
	}

	// Muted / no audio means no audio bits are subtracted.
	got = CalculateBitrate(5, 60, 0)
	want = int(math.Round((5*8192.0/60.0 - 0) * 0.95))
	if got.VideoKbps != want {
		t.Errorf("muted: video = %d, want %d", got.VideoKbps, want)
	}

	// Too small: clamp to 50 kbps and warn.
	got = CalculateBitrate(0.01, 60, 128)
	if !got.Clamped || got.VideoKbps != 50 || got.Warning == "" {
		t.Errorf("tiny goal: expected clamp to 50 with warning, got %+v", got)
	}
	if !strings.Contains(got.Warning, "50 kbps") {
		t.Errorf("warning should mention the clamp: %q", got.Warning)
	}

	// Goal cannot even cover the audio track: also clamp and explain.
	got = CalculateBitrate(0.5, 60, 128)
	if !got.Clamped || got.VideoKbps != 50 || got.Warning == "" {
		t.Errorf("goal below audio: expected clamp with warning, got %+v", got)
	}
	if !strings.Contains(strings.ToLower(got.Warning), "audio") {
		t.Errorf("warning should mention audio: %q", got.Warning)
	}

	// Invalid inputs must not produce negative or invalid bitrates.
	for _, tc := range []struct {
		mb, dur, audio float64
	}{
		{0, 60, 128},
		{-1, 60, 128},
		{10, 0, 128},
		{math.NaN(), 60, 0},
	} {
		p := CalculateBitrate(tc.mb, tc.dur, tc.audio)
		if p.VideoKbps != 0 || p.Clamped {
			t.Errorf("invalid input %+v should return zero plan, got %+v", tc, p)
		}
	}
}

func TestMakePlanTwoPassRules(t *testing.T) {
	avail := allTestEncoders()

	t.Run("cpu x264 goal + two-pass", func(t *testing.T) {
		plan, err := MakePlan(baseTestConfig(), avail)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.UseTwoPass || plan.Passes != 2 {
			t.Fatalf("expected 2 passes, got use=%v passes=%d", plan.UseTwoPass, plan.Passes)
		}
		if len(plan.Weights) != 2 || plan.Weights[0] != 0.35 || plan.Weights[1] != 0.65 {
			t.Errorf("unexpected weights: %v", plan.Weights)
		}
		if plan.Bitrate.VideoKbps != 2213 || plan.AudioCodec != "aac" {
			t.Errorf("unexpected plan: %+v", plan)
		}
	})

	t.Run("cpu x265 also two-pass", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Encoder = "libx265"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.UseTwoPass || plan.Passes != 2 {
			t.Errorf("x265 should support two-pass: %+v", plan)
		}
	})

	t.Run("blank goal means CRF and no two-pass", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.GoalMB = 0
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if plan.UseTwoPass || plan.Passes != 1 || plan.Bitrate.HasGoal {
			t.Errorf("blank goal must use single-pass CRF: %+v", plan)
		}
	})

	t.Run("two-pass off", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.TwoPass = false
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if plan.UseTwoPass || plan.Passes != 1 {
			t.Errorf("two-pass toggle off must use one pass: %+v", plan)
		}
	})

	t.Run("gpu encoder ignores two-pass", func(t *testing.T) {
		for _, enc := range []string{"h264_nvenc", "hevc_nvenc", "h264_amf", "h264_qsv", "h264_videotoolbox"} {
			cfg := baseTestConfig()
			cfg.Encoder = enc
			plan, err := MakePlan(cfg, avail)
			if err != nil {
				t.Fatalf("%s: %v", enc, err)
			}
			if plan.UseTwoPass || plan.Passes != 1 {
				t.Errorf("%s must not use two-pass: %+v", enc, plan)
			}
			if plan.Bitrate.VideoKbps != 2213 {
				t.Errorf("%s bitrate = %d, want 2213", enc, plan.Bitrate.VideoKbps)
			}
		}
	})

	t.Run("webm uses vp9 and opus without two-pass", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Format = "webm"
		cfg.Encoder = "libvpx-vp9"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if plan.UseTwoPass || plan.Passes != 1 {
			t.Errorf("vp9 must be single-pass: %+v", plan)
		}
		if plan.AudioCodec != "libopus" {
			t.Errorf("webm audio codec = %q, want libopus", plan.AudioCodec)
		}
		// Two-pass is only relevant for libx264/libx265, so video bitrate is still computed.
		if plan.Bitrate.VideoKbps != 2213 {
			t.Errorf("vp9 bitrate = %d, want 2213", plan.Bitrate.VideoKbps)
		}
	})

	t.Run("webm falls back to libvorbis", func(t *testing.T) {
		avail2 := allTestEncoders()
		delete(avail2, "libopus")
		cfg := baseTestConfig()
		cfg.Format = "webm"
		cfg.Encoder = "libvpx-vp9"
		plan, err := MakePlan(cfg, avail2)
		if err != nil {
			t.Fatal(err)
		}
		if plan.AudioCodec != "libvorbis" {
			t.Errorf("audio codec = %q, want libvorbis", plan.AudioCodec)
		}
	})

	t.Run("webm without a webm audio encoder fails", func(t *testing.T) {
		avail2 := allTestEncoders()
		delete(avail2, "libopus")
		delete(avail2, "libvorbis")
		cfg := baseTestConfig()
		cfg.Format = "webm"
		cfg.Encoder = "libvpx-vp9"
		if _, err := MakePlan(cfg, avail2); err == nil {
			t.Error("expected an error for webm without opus/vorbis")
		}
		cfg.AudioBitrate = "mute"
		if _, err := MakePlan(cfg, avail2); err != nil {
			t.Errorf("muted webm should work without audio encoders: %v", err)
		}
	})

	t.Run("mute and no-audio-set bitrate", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.AudioBitrate = "mute"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if plan.AudioCodec != "" || plan.Bitrate.AudioKbps != 0 {
			t.Errorf("mute: codec=%q audioKbps=%v", plan.AudioCodec, plan.Bitrate.AudioKbps)
		}
		if want := int(math.Round((18*8192.0/60.0 - 0) * 0.95)); plan.Bitrate.VideoKbps != want {
			t.Errorf("mute bitrate = %d, want %d", plan.Bitrate.VideoKbps, want)
		}

		cfg = baseTestConfig()
		cfg.HasAudio = false
		cfg.AudioBitrate = "128k"
		plan, err = MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if plan.AudioCodec != "" || plan.Bitrate.AudioKbps != 0 {
			t.Errorf("no audio stream: codec=%q audioKbps=%v", plan.AudioCodec, plan.Bitrate.AudioKbps)
		}
	})

	t.Run("incompatible encoder and format", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Format = "webm"
		cfg.Encoder = "libx264"
		if _, err := MakePlan(cfg, avail); err == nil {
			t.Error("expected an error for libx264 + webm")
		}
		cfg = baseTestConfig()
		cfg.Format = "mp4"
		cfg.Encoder = "libvpx-vp9"
		if _, err := MakePlan(cfg, avail); err == nil {
			t.Error("expected an error for libvpx-vp9 + mp4")
		}
	})

	t.Run("missing encoder or bad duration", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Encoder = "libvpx-vp9"
		cfg.Format = "webm"
		avail2 := allTestEncoders()
		delete(avail2, "libvpx-vp9")
		if _, err := MakePlan(cfg, avail2); err == nil || !strings.Contains(err.Error(), "WebM") {
			t.Errorf("expected helpful WebM error, got %v", err)
		}
		cfg = baseTestConfig()
		cfg.Duration = 0
		if _, err := MakePlan(cfg, avail); err == nil {
			t.Error("expected error for zero duration")
		}
		cfg = baseTestConfig()
		cfg.GoalMB = -1
		if _, err := MakePlan(cfg, avail); err == nil {
			t.Error("expected error for negative goal")
		}
	})

	t.Run("clamped goal still plans", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.GoalMB = 0.001
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Bitrate.Clamped || plan.Bitrate.VideoKbps != 50 || plan.Bitrate.Warning == "" {
			t.Errorf("expected clamped plan, got %+v", plan.Bitrate)
		}
	})
}

func TestScaleFilters(t *testing.T) {
	cases := map[string]string{
		"original": "",
		"1080p":    "scale=-2:'2*trunc(min(ih,1080)/2)'",
		"720p":     "scale=-2:'2*trunc(min(ih,720)/2)'",
		"480p":     "scale=-2:'2*trunc(min(ih,480)/2)'",
	}
	for scale, want := range cases {
		got, err := scaleFilterFor(scale)
		if err != nil {
			t.Fatalf("%s: %v", scale, err)
		}
		if got != want {
			t.Errorf("%s: filter = %q, want %q", scale, got, want)
		}
	}
	if _, err := scaleFilterFor("4k"); err == nil {
		t.Error("expected an error for an unknown scale")
	}
}

func TestPassArgsX264SinglePassCRF(t *testing.T) {
	avail := allTestEncoders()
	cfg := baseTestConfig()
	cfg.GoalMB = 0
	cfg.OutputPath = "out.mp4"
	plan, err := MakePlan(cfg, avail)
	if err != nil {
		t.Fatal(err)
	}
	args, err := plan.PassArgs(1, "", "NUL")
	if err != nil {
		t.Fatal(err)
	}
	if hasFlag(args, "-vf") {
		t.Errorf("original scale must not add -vf: %v", args)
	}
	if !hasAdjacent(args, "-c:v", "libx264") {
		t.Error("missing libx264")
	}
	if !hasAdjacent(args, "-crf", "23") || !hasAdjacent(args, "-preset", "medium") {
		t.Errorf("missing CRF/preset flags: %v", args)
	}
	if hasFlag(args, "-pass") || hasFlag(args, "-b:v") {
		t.Errorf("CRF mode must not have pass or bitrate flags: %v", args)
	}
	if !hasAdjacent(args, "-c:a", "aac") || !hasAdjacent(args, "-b:a", "128k") {
		t.Errorf("missing AAC audio flags: %v", args)
	}
	if !hasAdjacent(args, "-movflags", "+faststart") || !hasAdjacent(args, "-f", "mp4") {
		t.Errorf("missing MP4 output flags: %v", args)
	}
	if args[len(args)-1] != "out.mp4" {
		t.Errorf("output must be the final argument, got %q", args[len(args)-1])
	}
	progress, ok := argValue(args, "-progress")
	if !ok || progress != "pipe:1" {
		t.Errorf("missing -progress pipe:1: %v", args)
	}
}

func TestPassArgsTwoPassAndOutputs(t *testing.T) {
	avail := allTestEncoders()
	plan, err := MakePlan(baseTestConfig(), avail)
	if err != nil {
		t.Fatal(err)
	}

	p1, err := plan.PassArgs(1, "LOGPREFIX", "/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	if !hasAdjacent(p1, "-pass:v", "1") || !hasAdjacent(p1, "-passlogfile:v", "LOGPREFIX") {
		t.Errorf("pass 1 flags missing: %v", p1)
	}
	if !hasAdjacent(p1, "-b:v", "2213k") {
		t.Errorf("pass 1 bitrate missing: %v", p1)
	}
	if !hasFlag(p1, "-an") {
		t.Errorf("pass 1 must disable audio: %v", p1)
	}
	if hasFlag(p1, "-c:a") {
		t.Errorf("pass 1 must not set an audio codec: %v", p1)
	}
	if !hasAdjacent(p1, "-map", "0:v:0") || hasFlag(p1, "0:a:0?") {
		t.Errorf("pass 1 maps: %v", p1)
	}
	n := len(p1)
	if n < 4 || p1[n-4] != "-an" || p1[n-3] != "-f" || p1[n-2] != "null" || p1[n-1] != "/dev/null" {
		t.Errorf("pass 1 must end with -an -f null /dev/null: %v", p1)
	}
	if hasFlag(p1, plan.Config.OutputPath) {
		t.Error("pass 1 must not include the final output path")
	}

	p2, err := plan.PassArgs(2, "LOGPREFIX", "NUL")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-pass:v", "2", "-passlogfile:v", "LOGPREFIX", "-b:v", "2213k"} {
		if !hasFlag(p2, want) {
			t.Errorf("pass 2 missing %q: %v", want, p2)
		}
	}
	if !hasAdjacent(p2, "-map", "0:a:0?") {
		t.Errorf("pass 2 should map optional audio: %v", p2)
	}
	if !hasAdjacent(p2, "-c:a", "aac") || !hasAdjacent(p2, "-b:a", "128k") {
		t.Errorf("pass 2 missing audio flags: %v", p2)
	}
	if !hasAdjacent(p2, "-f", "mp4") || p2[len(p2)-1] != plan.Config.OutputPath {
		t.Errorf("pass 2 output flags wrong: %v", p2)
	}
	if hasFlag(p2, "-an") || hasFlag(p2, "null") {
		t.Errorf("pass 2 must write the real output: %v", p2)
	}

	if got := nullDevice(); got != "/dev/null" && got != "NUL" {
		t.Errorf("unexpected null device %q", got)
	}

	if _, err := plan.PassArgs(0, "L", "NUL"); err == nil {
		t.Error("pass 0 must fail")
	}
	if _, err := plan.PassArgs(3, "L", "NUL"); err == nil {
		t.Error("pass 3 must fail")
	}
	cfg := baseTestConfig()
	cfg.TwoPass = false
	noPass, err := MakePlan(cfg, avail)
	if err != nil {
		t.Fatalf("single-pass plan: %v", err)
	}
	if noPass.UseTwoPass || noPass.Passes != 1 {
		t.Fatalf("single-pass plan should have one pass: %+v", noPass)
	}
	if _, err := noPass.PassArgs(1, "", "NUL"); err != nil {
		t.Errorf("single pass must not need a passlog prefix: %v", err)
	}
	if _, err := plan.PassArgs(1, "", "NUL"); err == nil {
		t.Error("two-pass pass 1 must require a passlog prefix")
	}
}

func TestPassArgsEncoderFormatsAndAudio(t *testing.T) {
	avail := allTestEncoders()

	t.Run("x265 mp4 gets hvc1 tag", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Encoder = "libx265"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		args, err := plan.PassArgs(2, "LOG", "NUL")
		if err != nil {
			t.Fatal(err)
		}
		if !hasAdjacent(args, "-tag:v", "hvc1") {
			t.Errorf("HEVC in MP4 should set -tag:v hvc1: %v", args)
		}
		if !hasAdjacent(args, "-crf", "28") {
			// Goal mode uses bitrate, so check CRF mode separately.
			crfCfg := cfg
			crfCfg.GoalMB = 0
			crfPlan, err := MakePlan(crfCfg, avail)
			if err != nil {
				t.Fatalf("libx265 CRF plan: %v", err)
			}
			crfArgs, err := crfPlan.PassArgs(1, "", "NUL")
			if err != nil {
				t.Fatalf("libx265 CRF args: %v", err)
			}
			if !hasAdjacent(crfArgs, "-crf", "28") {
				t.Errorf("libx265 CRF args missing: %v", crfArgs)
			}
		}
	})

	t.Run("mkv container flags", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Format = "mkv"
		cfg.Encoder = "libx265"
		cfg.OutputPath = "out.mkv"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		args, err := plan.PassArgs(2, "LOG", "NUL")
		if err != nil {
			t.Fatal(err)
		}
		if !hasAdjacent(args, "-f", "matroska") {
			t.Errorf("mkv muxer missing: %v", args)
		}
		if hasFlag(args, "-movflags") || hasFlag(args, "-tag:v") {
			t.Errorf("mkv must not get MP4-only flags: %v", args)
		}
		if !hasAdjacent(args, "-c:a", "aac") {
			t.Errorf("mkv should use AAC: %v", args)
		}
	})

	t.Run("webm vp9 opus", func(t *testing.T) {
		cfg := baseTestConfig()
		cfg.Format = "webm"
		cfg.Encoder = "libvpx-vp9"
		cfg.OutputPath = "out.webm"
		plan, err := MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		args, err := plan.PassArgs(1, "", "NUL")
		if err != nil {
			t.Fatal(err)
		}
		if !hasAdjacent(args, "-c:v", "libvpx-vp9") || !hasAdjacent(args, "-c:a", "libopus") {
			t.Errorf("webm codecs wrong: %v", args)
		}
		if !hasAdjacent(args, "-f", "webm") || !hasAdjacent(args, "-b:v", "2213k") {
			t.Errorf("webm bitrate/muxer wrong: %v", args)
		}
		if !hasAdjacent(args, "-row-mt", "1") || !hasAdjacent(args, "-deadline", "good") {
			t.Errorf("vp9 tuning flags missing: %v", args)
		}
		if hasFlag(args, "-pass") {
			t.Errorf("vp9 single-pass must not include -pass: %v", args)
		}

		cfg.GoalMB = 0
		plan, err = MakePlan(cfg, avail)
		if err != nil {
			t.Fatal(err)
		}
		args, err = plan.PassArgs(1, "", "NUL")
		if err != nil {
			t.Fatal(err)
		}
		if !hasAdjacent(args, "-crf", "32") || !hasAdjacent(args, "-b:v", "0") {
			t.Errorf("vp9 CRF flags missing: %v", args)
		}
	})

	t.Run("mute and no-audio use -an", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mod  func(*EncodeConfig)
		}{
			{"mute", func(c *EncodeConfig) { c.AudioBitrate = "mute" }},
			{"no audio stream", func(c *EncodeConfig) { c.HasAudio = false }},
		} {
			cfg := baseTestConfig()
			tc.mod(&cfg)
			cfg.GoalMB = 0
			plan, err := MakePlan(cfg, avail)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			args, err := plan.PassArgs(1, "", "NUL")
			if err != nil {
				t.Fatal(err)
			}
			if !hasFlag(args, "-an") || hasFlag(args, "-c:a") || hasFlag(args, "-b:a") {
				t.Errorf("%s: expected only -an for audio, got %v", tc.name, args)
			}
		}
	})

	t.Run("scale adds filter", func(t *testing.T) {
		for _, scale := range []string{"1080p", "720p", "480p"} {
			cfg := baseTestConfig()
			cfg.Scale = scale
			cfg.GoalMB = 0
			plan, err := MakePlan(cfg, avail)
			if err != nil {
				t.Fatal(err)
			}
			args, err := plan.PassArgs(1, "", "NUL")
			if err != nil {
				t.Fatal(err)
			}
			want, _ := scaleFilterFor(scale)
			if got, ok := argValue(args, "-vf"); !ok || got != want {
				t.Errorf("%s: -vf = %q (ok=%v), want %q", scale, got, ok, want)
			}
		}
	})

	t.Run("gpu encoders get rate control flags", func(t *testing.T) {
		type check struct {
			crf  []string
			goal []string
		}
		checks := map[string]check{
			"h264_nvenc":        {[]string{"-rc", "vbr", "-cq", "23", "-b:v", "0"}, []string{"-rc", "vbr", "-b:v", "2213k", "-maxrate", "2213k"}},
			"hevc_nvenc":        {[]string{"-rc", "vbr", "-cq", "23", "-b:v", "0"}, []string{"-b:v", "2213k", "-maxrate", "2213k"}},
			"h264_amf":          {[]string{"-rc", "cqp", "-qp_i", "23"}, []string{"-rc", "vbr_peak", "-b:v", "2213k", "-maxrate", "2213k"}},
			"h264_qsv":          {[]string{"-global_quality", "23"}, []string{"-b:v", "2213k", "-maxrate", "2213k"}},
			"h264_videotoolbox": {[]string{"-q:v", "65", "-allow_sw", "1"}, []string{"-b:v", "2213k", "-maxrate", "2213k"}},
		}
		for enc, want := range checks {
			for _, goalMode := range []bool{false, true} {
				cfg := baseTestConfig()
				cfg.Encoder = enc
				if !goalMode {
					cfg.GoalMB = 0
				}
				plan, err := MakePlan(cfg, avail)
				if err != nil {
					t.Fatalf("%s: %v", enc, err)
				}
				args, err := plan.PassArgs(1, "", "NUL")
				if err != nil {
					t.Fatal(err)
				}
				wantSeq := want.crf
				if goalMode {
					wantSeq = want.goal
				}
				for _, flag := range wantSeq {
					if !hasFlag(args, flag) {
						t.Errorf("%s goal=%v: missing %q in %v", enc, goalMode, flag, args)
						break
					}
				}
			}
		}
	})
}

func TestParseEncoderList(t *testing.T) {
	out := `Encoders:
 V..... = Video
 ------
 V....D libx264              libx264 H.264 / AVC (codec h264)
 V....D libx265              libx265 H.265 / HEVC (codec hevc)
 V....D h264_nvenc           NVIDIA NVENC H.264 encoder (codec h264)
 V..... libvpx-vp9           libvpx VP9 (codec vp9)
 A....D aac                  AAC (Advanced Audio Coding)
 A....D libopus              libopus Opus (codec opus)
`
	avail := parseEncoderList(out)
	for _, name := range []string{"libx264", "libx265", "h264_nvenc", "libvpx-vp9", "aac", "libopus"} {
		if !avail[name] {
			t.Errorf("expected %s to be parsed", name)
		}
	}
	if avail["Video"] || avail["------"] || avail["Encoders:"] {
		t.Errorf("header lines must be ignored: %v", avail)
	}

	catalog := catalogFromAvailable(avail)
	if got := len(catalog.Encoders); got != 4 {
		t.Fatalf("catalog size = %d, want 4", got)
	}
	mp4 := catalog.EncodersForFormat("mp4")
	if len(mp4) != 3 || mp4[0].Name != "libx264" || mp4[1].Name != "libx265" || mp4[2].Name != "h264_nvenc" {
		t.Errorf("unexpected mp4 encoder order: %+v", mp4)
	}
	webm := catalog.EncodersForFormat("webm")
	if len(webm) != 1 || webm[0].Name != "libvpx-vp9" {
		t.Errorf("unexpected webm encoders: %+v", webm)
	}
}

func TestFilterHardwareEncoders(t *testing.T) {
	catalog := catalogFromAvailable(allTestEncoders())
	var (
		mu     sync.Mutex
		probed = map[string]bool{}
	)
	usable := func(enc EncoderOption) bool {
		mu.Lock()
		probed[enc.Name] = true
		mu.Unlock()
		return enc.Name == "h264_amf" || enc.Name == "h264_videotoolbox"
	}
	filtered := filterHardwareEncoders(catalog, usable)

	for _, name := range []string{"libx264", "libx265", "libvpx-vp9"} {
		if probed[name] {
			t.Errorf("CPU encoder %s must not be probed", name)
		}
	}
	for _, name := range []string{"h264_nvenc", "hevc_nvenc", "h264_amf", "h264_qsv", "h264_videotoolbox"} {
		if !probed[name] {
			t.Errorf("GPU encoder %s was not probed", name)
		}
	}
	var got []string
	for _, enc := range filtered.Encoders {
		got = append(got, enc.Name)
	}
	want := []string{"libx264", "libx265", "h264_amf", "h264_videotoolbox", "libvpx-vp9"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("filtered encoders = %v, want %v", got, want)
	}
	if len(catalog.Encoders) != len(knownEncoders) {
		t.Error("filterHardwareEncoders must not mutate the input catalog")
	}
}

func TestEstimateRemaining(t *testing.T) {
	if d, ok := estimateRemaining(100, 40, 2, 1, []float64{1}); !ok || d != 30*time.Second {
		t.Errorf("single pass ETA = %v (%v), want 30s", d, ok)
	}
	if d, ok := estimateRemaining(10, 0, 2, 2, []float64{0.35, 0.65}); !ok || d != 5*time.Second {
		t.Errorf("pass 2 ETA = %v (%v), want 5s", d, ok)
	}
	// Pass 1 includes the weighted future pass: (10 + 10*0.65/0.35)/2 s.
	wantSecs := (10 + 10*0.65/0.35) / 2
	want := time.Duration(wantSecs * float64(time.Second))
	if d, ok := estimateRemaining(10, 0, 2, 1, []float64{0.35, 0.65}); !ok || d != want {
		t.Errorf("pass 1 ETA = %v (%v), want %v", d, ok, want)
	}
	if _, ok := estimateRemaining(10, 0, 0, 1, []float64{1}); ok {
		t.Error("zero speed must not produce an ETA")
	}
	if _, ok := estimateRemaining(10, 20, 2, 1, []float64{1}); !ok {
		t.Error("finished media should still be valid (zero ETA)")
	}
}

func TestParseSpeed(t *testing.T) {
	for in, want := range map[string]float64{"2.4x": 2.4, "N/A": 0, "": 0, "1.01e+02x": 101, "-1x": 0, "fast": 0} {
		if got := parseSpeed(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("parseSpeed(%q) = %v, want %v", in, got, want)
		}
	}
}

// ---------- real FFmpeg integration tests ----------

func requireFFmpeg(t *testing.T) EncoderCatalog {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping ffmpeg integration test in -short mode")
	}
	if tools := resolveTools(); tools.ffmpeg == "" || tools.ffprobe == "" {
		t.Skip("ffmpeg or ffprobe not found")
	}
	catalog, err := detectEncoders()
	if err != nil {
		t.Skipf("detectEncoders: %v", err)
	}
	return catalog
}

func makeTestClip(t *testing.T, dir string, seconds int) string {
	t.Helper()
	return makeClipAtSize(t, dir, "source.mp4", "320x240", seconds, true)
}

func makeClipAtSize(t *testing.T, dir, name, size string, seconds int, withAudio bool) string {
	t.Helper()
	in := filepath.Join(dir, name)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=30:duration=" + itoa(seconds),
	}
	if withAudio {
		args = append(args,
			"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration="+itoa(seconds),
		)
	}
	args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-crf", "30")
	if withAudio {
		args = append(args, "-c:a", "aac", "-b:a", "96k", "-shortest")
	}
	args = append(args, in)
	cmd := exec.Command(ffmpegBinary(), args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("could not generate a sample video with this ffmpeg build: %v\n%s", err, out)
	}
	return in
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func TestExecuteEncodeGoalSizeTwoPass(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libx264"] {
		t.Skip("libx264 not available")
	}
	dir := t.TempDir()
	in := makeTestClip(t, dir, 3)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "goal_x264.mp4")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mp4", Encoder: "libx264",
		GoalMB: 0.35, Scale: "480p", AudioBitrate: "64k", TwoPass: true,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.UseTwoPass || plan.Bitrate.VideoKbps != 847 {
		t.Fatalf("unexpected plan: passes=%d bitrate=%d", plan.Passes, plan.Bitrate.VideoKbps)
	}

	var events []EncodeProgress
	res := ExecuteEncode(context.Background(), plan, func(p EncodeProgress) { events = append(events, p) })
	if !res.Success {
		t.Fatalf("encode failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	if res.Canceled {
		t.Fatal("successful encode marked canceled")
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != res.OutputSize || res.OutputSize <= 0 {
		t.Errorf("result size %d does not match file size %d", res.OutputSize, fi.Size())
	}
	limit := int64(math.Round(0.35 * float64(bytesPerMB)))
	if fi.Size() > limit {
		t.Errorf("output %d bytes exceeds goal %d bytes", fi.Size(), limit)
	}
	if fi.Size() < limit/2 {
		t.Errorf("output %d bytes is much smaller than goal %d bytes", fi.Size(), limit)
	}
	if res.Elapsed <= 0 {
		t.Error("elapsed time should be positive")
	}

	// Progress must advance smoothly from 0 to 1 across both passes.
	if len(events) < 4 {
		t.Fatalf("expected progress events across two passes, got %d: %+v", len(events), events)
	}
	sawPass1, sawPass2, sawEnd := false, false, false
	last := -1.0
	for _, ev := range events {
		if ev.Fraction < last-1e-9 {
			t.Errorf("progress went backwards: %v after %v (%+v)", ev.Fraction, last, ev)
		}
		last = ev.Fraction
		if ev.Pass == 1 {
			sawPass1 = true
		}
		if ev.Pass == 2 {
			sawPass2 = true
		}
		if ev.PassComplete {
			sawEnd = true
		}
	}
	if !sawPass1 || !sawPass2 || !sawEnd {
		t.Errorf("missing pass coverage: p1=%v p2=%v end=%v events=%+v", sawPass1, sawPass2, sawEnd, events)
	}
	if last != 1 {
		t.Errorf("final progress = %v, want 1", last)
	}

	// The 320x240 source must not be upscaled to 480p, and the result must be valid media.
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of output failed: %v", err)
	}
	if outInfo.Width != 320 || outInfo.Height != 240 {
		t.Errorf("resolution = %dx%d, want 320x240 (no upscale)", outInfo.Width, outInfo.Height)
	}
	if outInfo.VideoCodec != "h264" || outInfo.AudioCodec != "aac" || !outInfo.HasAudio {
		t.Errorf("unexpected output streams: video=%s audio=%s hasAudio=%v", outInfo.VideoCodec, outInfo.AudioCodec, outInfo.HasAudio)
	}
}

func TestExecuteEncodeX265TwoPass(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libx265"] {
		t.Skip("libx265 not available")
	}
	dir := t.TempDir()
	in := makeTestClip(t, dir, 3)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "goal_x265.mkv")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mkv", Encoder: "libx265",
		GoalMB: 0.35, Scale: "original", AudioBitrate: "64k", TwoPass: true,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	res := ExecuteEncode(context.Background(), plan, nil)
	if !res.Success {
		t.Fatalf("x265 encode failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	limit := int64(math.Round(0.35 * float64(bytesPerMB)))
	if fi.Size() > limit {
		t.Errorf("x265 output %d bytes exceeds goal %d bytes", fi.Size(), limit)
	}
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of x265 output failed: %v", err)
	}
	if outInfo.VideoCodec != "hevc" || outInfo.AudioCodec != "aac" {
		t.Errorf("unexpected x265 output codecs: video=%s audio=%s", outInfo.VideoCodec, outInfo.AudioCodec)
	}
}

func TestExecuteEncodeWebMVP9SinglePass(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libvpx-vp9"] || !catalog.Available["libopus"] {
		t.Skip("libvpx-vp9 or libopus not available")
	}
	dir := t.TempDir()
	in := makeTestClip(t, dir, 3)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "goal_vp9.webm")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "webm", Encoder: "libvpx-vp9",
		GoalMB: 0.5, Scale: "original", AudioBitrate: "64k", TwoPass: true,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UseTwoPass || plan.Passes != 1 {
		t.Fatalf("VP9 must be single pass: %+v", plan)
	}
	res := ExecuteEncode(context.Background(), plan, nil)
	if !res.Success {
		t.Fatalf("VP9 encode failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	limit := int64(math.Round(0.5 * float64(bytesPerMB)))
	if fi.Size() > limit {
		t.Errorf("VP9 output %d bytes exceeds goal %d bytes", fi.Size(), limit)
	}
	if fi.Size() < limit/3 {
		t.Errorf("VP9 output %d bytes is much smaller than goal %d bytes", fi.Size(), limit)
	}
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of VP9 output failed: %v", err)
	}
	if outInfo.VideoCodec != "vp9" || outInfo.AudioCodec != "opus" || !outInfo.HasAudio {
		t.Errorf("unexpected webm output streams: video=%s audio=%s hasAudio=%v", outInfo.VideoCodec, outInfo.AudioCodec, outInfo.HasAudio)
	}
}

func TestExecuteEncodeDownscalePreservesAspect(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libx264"] {
		t.Skip("libx264 not available")
	}
	dir := t.TempDir()
	in := makeClipAtSize(t, dir, "hd.mp4", "1280x720", 1, false)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "scaled.mp4")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mp4", Encoder: "libx264",
		GoalMB: 0, Scale: "480p", AudioBitrate: "mute",
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	res := ExecuteEncode(context.Background(), plan, nil)
	if !res.Success {
		t.Fatalf("downscale encode failed: %v\ndetail: %s", res.Err, res.Detail)
	}
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of downscaled output failed: %v", err)
	}
	// 1280x720 keeps its aspect ratio and becomes 854x480 (even width).
	if outInfo.Width != 854 || outInfo.Height != 480 {
		t.Errorf("scaled resolution = %dx%d, want 854x480", outInfo.Width, outInfo.Height)
	}
}

func TestExecuteEncodeHardwareEncoderIfAvailable(t *testing.T) {
	build := requireFFmpeg(t)
	catalog := probeHardwareEncoders(build)
	var gpu []EncoderOption
	for _, enc := range catalog.Encoders {
		if enc.Hardware {
			gpu = append(gpu, enc)
		}
	}
	if len(gpu) == 0 {
		t.Skip("no usable GPU encoder on this machine")
	}
	enc := gpu[0]
	dir := t.TempDir()
	in := makeClipAtSize(t, dir, "hw_source.mp4", "320x240", 2, true)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "hw_"+enc.Name+".mp4")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mp4", Encoder: enc.Name,
		GoalMB: 0.35, Scale: "original", AudioBitrate: "64k", TwoPass: true,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatalf("%s plan: %v", enc.Name, err)
	}
	if plan.UseTwoPass || plan.Passes != 1 {
		t.Fatalf("%s must encode in one pass: %+v", enc.Name, plan)
	}
	res := ExecuteEncode(context.Background(), plan, nil)
	if !res.Success {
		t.Fatalf("%s encode failed: %v\ndetail: %s", enc.Name, res.Err, res.Detail)
	}
	outInfo, err := probeMedia(out)
	if err != nil {
		t.Fatalf("probe of %s output failed: %v", enc.Name, err)
	}
	if outInfo.VideoCodec != enc.Codec || outInfo.AudioCodec != "aac" || !outInfo.HasAudio {
		t.Errorf("%s output streams: video=%s audio=%s hasAudio=%v", enc.Name, outInfo.VideoCodec, outInfo.AudioCodec, outInfo.HasAudio)
	}
	if res.OutputSize <= 0 {
		t.Errorf("%s output size = %d", enc.Name, res.OutputSize)
	}
	t.Logf("%s encoded %d bytes (goal 0.35 MB)", enc.Name, res.OutputSize)
}

func TestExecuteEncodeCancelRemovesPartialOutput(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libx264"] {
		t.Skip("libx264 not available")
	}
	dir := t.TempDir()
	in := makeTestClip(t, dir, 3)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "cancel_me.mp4")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mp4", Encoder: "libx264",
		GoalMB: 0.4, Scale: "original", AudioBitrate: "64k", TwoPass: true,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := false
	res := ExecuteEncode(ctx, plan, func(p EncodeProgress) {
		if !canceled && p.Pass == 2 {
			canceled = true
			cancel()
		}
	})
	if !res.Canceled {
		t.Fatalf("expected canceled result, got %+v", res)
	}
	if res.Success {
		t.Error("canceled result must not be successful")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("partial output should be removed after cancel, stat err = %v", err)
	}
	// The source file must remain untouched.
	if fi, err := os.Stat(in); err != nil || fi.Size() == 0 {
		t.Errorf("source file was damaged: %v", err)
	}
}

func TestExecuteEncodeFailureReportsDetailAndCleansUp(t *testing.T) {
	catalog := requireFFmpeg(t)
	if !catalog.Available["libx264"] {
		t.Skip("libx264 not available")
	}
	dir := t.TempDir()
	in := makeTestClip(t, dir, 2)
	info, err := probeMedia(in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "missing-folder", "nope.mp4")
	cfg := EncodeConfig{
		InputPath: in, OutputPath: out, Format: "mp4", Encoder: "libx264",
		GoalMB: 0.4, Scale: "original", AudioBitrate: "64k", TwoPass: false,
		Duration: info.Duration, HasAudio: info.HasAudio,
	}
	plan, err := MakePlan(cfg, catalog.Available)
	if err != nil {
		t.Fatal(err)
	}
	res := ExecuteEncode(context.Background(), plan, nil)
	if res.Success || res.Canceled {
		t.Fatalf("expected a normal failure, got %+v", res)
	}
	if res.Err == nil {
		t.Error("failed result should carry an error")
	}
	if strings.TrimSpace(res.Detail) == "" {
		t.Error("failed result should carry ffmpeg's error output")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("output should not exist after failure, stat err = %v", err)
	}
}
