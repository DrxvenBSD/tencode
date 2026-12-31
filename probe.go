package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// MediaInfo is the subset of ffprobe metadata that T-encode uses.
type MediaInfo struct {
	InputPath  string
	FileName   string
	SizeBytes  int64
	Duration   float64 // seconds
	Width      int
	Height     int
	FPS        float64
	HasAudio   bool
	VideoCodec string
	AudioCodec string
}

type probeOutput struct {
	Format  probeFormat   `json:"format"`
	Streams []probeStream `json:"streams"`
}

type probeFormat struct {
	Duration string `json:"duration"`
	Size     string `json:"size"`
}

type probeStream struct {
	CodecType    string           `json:"codec_type"`
	CodecName    string           `json:"codec_name"`
	Width        int              `json:"width"`
	Height       int              `json:"height"`
	AvgFrameRate string           `json:"avg_frame_rate"`
	RFrameRate   string           `json:"r_frame_rate"`
	Duration     string           `json:"duration"`
	Disposition  probeDisposition `json:"disposition"`
}

type probeDisposition struct {
	AttachedPic int `json:"attached_pic"`
}

// probeMedia runs ffprobe on path and converts its JSON output to MediaInfo.
func probeMedia(path string) (MediaInfo, error) {
	cmd := exec.Command(
		ffprobeBinary(),
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return MediaInfo{}, fmt.Errorf("ffprobe could not read %q", filepath.Base(path))
	}
	return parseProbeJSON(path, out)
}

// parseProbeJSON parses the JSON emitted by ffprobe.
func parseProbeJSON(path string, data []byte) (MediaInfo, error) {
	var raw probeOutput
	if err := json.Unmarshal(data, &raw); err != nil {
		return MediaInfo{}, fmt.Errorf("invalid ffprobe output: %w", err)
	}

	info := MediaInfo{
		InputPath: path,
		FileName:  filepath.Base(path),
	}

	var (
		video      *probeStream
		firstAudio *probeStream
		maxStream  float64
	)
	for i := range raw.Streams {
		s := &raw.Streams[i]
		if d := parsePositiveFloat(s.Duration); d > maxStream {
			maxStream = d
		}
		switch s.CodecType {
		case "video":
			if video == nil && s.Width > 0 && s.Height > 0 && s.Disposition.AttachedPic == 0 {
				video = s
			}
		case "audio":
			if firstAudio == nil {
				firstAudio = s
			}
		}
	}
	if video == nil {
		return MediaInfo{}, fmt.Errorf("no video stream found in %q", filepath.Base(path))
	}

	info.Width = video.Width
	info.Height = video.Height
	info.VideoCodec = video.CodecName
	info.FPS = parseRational(video.AvgFrameRate)
	if info.FPS <= 0 {
		info.FPS = parseRational(video.RFrameRate)
	}

	info.Duration = parsePositiveFloat(raw.Format.Duration)
	if info.Duration <= 0 {
		info.Duration = maxStream
	}
	if info.Duration <= 0 || math.IsNaN(info.Duration) || math.IsInf(info.Duration, 0) {
		return MediaInfo{}, fmt.Errorf("could not determine the duration of %q", filepath.Base(path))
	}

	if n, err := strconv.ParseInt(strings.TrimSpace(raw.Format.Size), 10, 64); err == nil && n > 0 {
		info.SizeBytes = n
	} else if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		info.SizeBytes = fi.Size()
	}

	if firstAudio != nil {
		info.HasAudio = true
		info.AudioCodec = firstAudio.CodecName
	}

	return info, nil
}

func parsePositiveFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// parseRational converts ffprobe ratios such as "30000/1001" to a float.
func parseRational(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "N/A" {
		return 0
	}
	if num, den, ok := strings.Cut(s, "/"); ok {
		n, err1 := strconv.ParseFloat(strings.TrimSpace(num), 64)
		d, err2 := strconv.ParseFloat(strings.TrimSpace(den), 64)
		if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
			return 0
		}
		v := n / d
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	return parsePositiveFloat(s)
}

// formatClock formats seconds as HH:MM:SS.
func formatClock(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	total := int64(math.Round(seconds))
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, (total%3600)/60, total%60)
}

// formatBytes formats a byte count with binary units.
func formatBytes(n int64) string {
	if n < 0 {
		n = -n
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
	)
	switch {
	case n >= tb:
		return fmt.Sprintf("%.2f TB", float64(n)/float64(tb))
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// formatFPS prints a frame rate with up to three decimals and no trailing zeros.
func formatFPS(fps float64) string {
	if fps <= 0 {
		return "n/a"
	}
	s := strconv.FormatFloat(fps, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}
