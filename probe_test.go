package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProbeJSON(t *testing.T) {
	data := `{
		"streams": [
			{
				"codec_type": "video",
				"codec_name": "mjpeg",
				"width": 600,
				"height": 600,
				"avg_frame_rate": "0/0",
				"r_frame_rate": "90000/1",
				"disposition": {"attached_pic": 1}
			},
			{
				"codec_type": "video",
				"codec_name": "h264",
				"width": 1280,
				"height": 720,
				"avg_frame_rate": "30000/1001",
				"r_frame_rate": "60/1",
				"duration": "10.5",
				"disposition": {"attached_pic": 0}
			},
			{
				"codec_type": "audio",
				"codec_name": "aac",
				"duration": "62.5"
			}
		],
		"format": {
			"duration": "62.5",
			"size": "10485760"
		}
	}`
	info, err := parseProbeJSON(filepath.Join("videos", "sample.mov"), []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if info.FileName != "sample.mov" {
		t.Errorf("FileName = %q", info.FileName)
	}
	if info.Width != 1280 || info.Height != 720 {
		t.Errorf("resolution = %dx%d, want 1280x720", info.Width, info.Height)
	}
	if info.VideoCodec != "h264" {
		t.Errorf("VideoCodec = %q, want h264", info.VideoCodec)
	}
	if math.Abs(info.FPS-29.97002997) > 1e-5 {
		t.Errorf("FPS = %v, want 29.97", info.FPS)
	}
	if info.Duration != 62.5 {
		t.Errorf("Duration = %v, want 62.5", info.Duration)
	}
	if info.SizeBytes != 10485760 {
		t.Errorf("SizeBytes = %d, want 10485760", info.SizeBytes)
	}
	if !info.HasAudio || info.AudioCodec != "aac" {
		t.Errorf("audio = %v/%q, want true/aac", info.HasAudio, info.AudioCodec)
	}
}

func TestParseProbeJSONFallbacks(t *testing.T) {
	// Duration comes from the video stream when format duration is missing,
	// FPS falls back to r_frame_rate, and attached cover art is ignored.
	data := `{
		"streams": [
			{"codec_type": "video", "codec_name": "cover", "width": 500, "height": 500, "disposition": {"attached_pic": 1}},
			{"codec_type": "video", "codec_name": "hevc", "width": 640, "height": 360, "avg_frame_rate": "0/0", "r_frame_rate": "24000/1001", "duration": "12.25"},
			{"codec_type": "audio", "codec_name": "opus"}
		],
		"format": {"duration": "N/A", "size": "not-a-number"}
	}`
	info, err := parseProbeJSON("clip.mkv", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 640 || info.Height != 360 {
		t.Errorf("resolution = %dx%d, want 640x360", info.Width, info.Height)
	}
	if info.Duration != 12.25 {
		t.Errorf("Duration = %v, want 12.25", info.Duration)
	}
	if math.Abs(info.FPS-23.976023) > 1e-4 {
		t.Errorf("FPS = %v, want 23.976", info.FPS)
	}
	if !info.HasAudio || info.AudioCodec != "opus" {
		t.Errorf("audio = %v/%q", info.HasAudio, info.AudioCodec)
	}
}

func TestParseProbeJSONNoAudioAndErrors(t *testing.T) {
	data := `{
		"streams": [
			{"codec_type": "video", "codec_name": "vp9", "width": 1920, "height": 1080, "avg_frame_rate": "30/1", "duration": "5"}
		],
		"format": {"duration": "5", "size": "12345"}
	}`
	info, err := parseProbeJSON("silent.webm", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if info.HasAudio || info.AudioCodec != "" {
		t.Errorf("expected no audio, got %v/%q", info.HasAudio, info.AudioCodec)
	}
	if info.FPS != 30 || info.SizeBytes != 12345 {
		t.Errorf("unexpected fps/size: %v/%d", info.FPS, info.SizeBytes)
	}

	if _, err := parseProbeJSON("bad.json", []byte("{not json")); err == nil {
		t.Error("expected an error for invalid JSON")
	}
	if _, err := parseProbeJSON("audio-only.m4a", []byte(`{"streams":[{"codec_type":"audio","codec_name":"aac"}],"format":{"duration":"10"}}`)); err == nil || !strings.Contains(err.Error(), "no video stream") {
		t.Errorf("expected no-video error, got %v", err)
	}
	if _, err := parseProbeJSON("nodur.mp4", []byte(`{"streams":[{"codec_type":"video","width":10,"height":10}],"format":{}}`)); err == nil || !strings.Contains(err.Error(), "duration") {
		t.Errorf("expected duration error, got %v", err)
	}
}

func TestParseRational(t *testing.T) {
	cases := map[string]float64{
		"30/1":       30,
		"30000/1001": 29.97002997002997,
		"0/0":        0,
		"25/0":       0,
		"N/A":        0,
		"":           0,
		"24":         24,
		"-30/1":      0,
		"abc/def":    0,
	}
	for in, want := range cases {
		if got := parseRational(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("parseRational(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFormatHelpers(t *testing.T) {
	clock := map[float64]string{
		0:      "00:00:00",
		6.2:    "00:00:06",
		59.6:   "00:01:00",
		60:     "00:01:00",
		3661:   "01:01:01",
		360000: "100:00:00",
		-5:     "00:00:00",
	}
	for sec, want := range clock {
		if got := formatClock(sec); got != want {
			t.Errorf("formatClock(%v) = %q, want %q", sec, got, want)
		}
	}

	if got := formatBytes(0); got != "0 B" {
		t.Errorf("formatBytes(0) = %q", got)
	}
	if got := formatBytes(1024); got != "1.0 KB" {
		t.Errorf("formatBytes(1024) = %q", got)
	}
	if got := formatBytes(bytesPerMB); got != "1.00 MB" {
		t.Errorf("formatBytes(1 MiB) = %q", got)
	}
	if got := formatBytes(3 * 1024 * 1024 * 1024); got != "3.00 GB" {
		t.Errorf("formatBytes(3 GiB) = %q", got)
	}

	fps := map[float64]string{30: "30", 29.97: "29.97", 23.976: "23.976", 0: "n/a"}
	for in, want := range fps {
		if got := formatFPS(in); got != want {
			t.Errorf("formatFPS(%v) = %q, want %q", in, got, want)
		}
	}
}
