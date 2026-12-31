package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// CutConfig is a complete, validated snapshot of one cut job. Start and End
// are positions in the source video, in seconds.
type CutConfig struct {
	InputPath      string
	OutputPath     string
	Start          float64
	End            float64
	ClipLength     float64
	SourceDuration float64
	VideoCodec     string
}

// CutPlan is a ready-to-run cut. FFmpeg copies the video and audio streams
// without re-encoding, so a cut is fast and keeps the original quality.
type CutPlan struct {
	Config CutConfig
}

// MakeCutPlan validates cfg and fills in the clip length. Start and End are
// checked against the source duration; the output path must have a video file
// extension so FFmpeg can pick the container.
func MakeCutPlan(cfg CutConfig) (CutPlan, error) {
	if strings.TrimSpace(cfg.InputPath) == "" {
		return CutPlan{}, errors.New("no input video selected")
	}
	if strings.TrimSpace(cfg.OutputPath) == "" {
		return CutPlan{}, errors.New("Output path cannot be empty. Select Output Path and press Enter to edit it.")
	}
	if hasTrailingSeparator(cfg.OutputPath) {
		return CutPlan{}, errors.New("Output path must include a file name, for example clip.mp4.")
	}
	if !knownCutExt(filepath.Ext(cfg.OutputPath)) {
		return CutPlan{}, errors.New("Output path needs a video file extension, for example clip.mp4.")
	}
	if cfg.SourceDuration <= 0 || math.IsNaN(cfg.SourceDuration) || math.IsInf(cfg.SourceDuration, 0) {
		return CutPlan{}, errors.New("the video duration is unknown, so it cannot be cut")
	}
	if cfg.Start < 0 || math.IsNaN(cfg.Start) || math.IsInf(cfg.Start, 0) {
		return CutPlan{}, errors.New("Start must be a time at or after 0.")
	}
	if cfg.Start >= cfg.SourceDuration {
		return CutPlan{}, fmt.Errorf("Start must be before the end of the video (%s).", formatCutClock(cfg.SourceDuration))
	}
	if math.IsNaN(cfg.End) || math.IsInf(cfg.End, 0) || cfg.End > cfg.SourceDuration+cutTimeTolerance {
		return CutPlan{}, fmt.Errorf("End is past the end of the video (%s).", formatCutClock(cfg.SourceDuration))
	}
	if cfg.End <= cfg.Start {
		return CutPlan{}, errors.New("Start must be before End.")
	}
	cfg.ClipLength = cfg.End - cfg.Start
	return CutPlan{Config: cfg}, nil
}

// cutTimeTolerance absorbs floating point noise when a time equals the
// probed source duration.
const cutTimeTolerance = 1e-3

// Args builds the FFmpeg argument list. -ss before -i seeks fast to the
// keyframe at or before Start, and -t limits the output to the requested
// length. Because the streams are copied, the clip can include a little extra
// footage between that keyframe and Start.
func (p CutPlan) Args() []string {
	cfg := p.Config
	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-nostdin",
		"-y",
		"-progress", "pipe:1",
		"-nostats",
		"-ss", formatFFmpegTime(cfg.Start),
		"-i", cfg.InputPath,
		"-t", formatFFmpegTime(cfg.ClipLength),
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-c", "copy",
		"-avoid_negative_ts", "make_zero",
	}
	if strings.EqualFold(filepath.Ext(cfg.OutputPath), ".mp4") && strings.EqualFold(cfg.VideoCodec, "hevc") {
		args = append(args, "-tag:v", "hvc1")
	}
	args = append(args, cfg.OutputPath)
	return args
}

// formatFFmpegTime prints seconds with millisecond precision for FFmpeg.
func formatFFmpegTime(seconds float64) string {
	return strconv.FormatFloat(seconds, 'f', 3, 64)
}

// ExecuteCut runs plan and reports progress as it goes. On failure or
// cancellation it removes the partial output file.
func ExecuteCut(ctx context.Context, plan CutPlan, onProgress func(EncodeProgress)) EncodeResult {
	started := time.Now()
	res := EncodeResult{OutputPath: plan.Config.OutputPath}
	fail := func(err error, detail string) EncodeResult {
		res.Elapsed = time.Since(started)
		if rmErr := os.Remove(plan.Config.OutputPath); rmErr != nil && !os.IsNotExist(rmErr) {
			res.CleanupErr = rmErr
		}
		if ctx.Err() != nil {
			res.Canceled = true
			res.Err = ctx.Err()
			return res
		}
		res.Err = err
		res.Detail = detail
		return res
	}

	if onProgress != nil {
		onProgress(EncodeProgress{Pass: 1, Passes: 1, Duration: plan.Config.ClipLength, Fraction: 0})
	}
	err, detail := runFFmpegPass(ctx, plan.Args(), 1, 1, 0, 1, plan.Config.ClipLength, onProgress)
	if err != nil {
		if strings.TrimSpace(detail) == "" {
			detail = err.Error()
		}
		return fail(errors.New("ffmpeg could not finish the cut"), detail)
	}

	info, err := os.Stat(plan.Config.OutputPath)
	if err != nil {
		return fail(fmt.Errorf("the cut finished, but the output file could not be read: %w", err), "")
	}
	if info.IsDir() {
		return fail(errors.New("the cut finished, but the output path is a directory"), "")
	}

	// Stream copy starts at the keyframe before Start, so the written file can
	// be longer than requested. Probe it so the result shows the real length.
	if outInfo, probeErr := probeMedia(plan.Config.OutputPath); probeErr == nil && outInfo.Duration > 0 {
		res.OutputDuration = outInfo.Duration
	}

	res.Success = true
	res.OutputSize = info.Size()
	res.Elapsed = time.Since(started)
	if onProgress != nil {
		onProgress(EncodeProgress{
			Pass:         1,
			Passes:       1,
			OutTime:      plan.Config.ClipLength,
			Duration:     plan.Config.ClipLength,
			Fraction:     1,
			PassComplete: true,
		})
	}
	return res
}

// parseCutRange turns the typed Start and End fields into seconds. A blank
// Start means 0, and a blank End means the end of the video.
func parseCutRange(rawStart, rawEnd string, duration float64) (start, end float64, err error) {
	rawStart = strings.TrimSpace(rawStart)
	rawEnd = strings.TrimSpace(rawEnd)
	start = 0
	end = duration
	if rawStart != "" {
		start, err = parseCutTime(rawStart)
		if err != nil {
			return 0, 0, errors.New("Start must be a time like 90, 1:30, or 00:01:30.")
		}
	}
	if rawEnd != "" {
		end, err = parseCutTime(rawEnd)
		if err != nil {
			return 0, 0, errors.New("End must be a time like 90, 1:30, or 00:01:30.")
		}
	}
	if duration > 0 {
		if start >= duration {
			return 0, 0, fmt.Errorf("Start must be before the end of the video (%s).", formatCutClock(duration))
		}
		if end > duration+cutTimeTolerance {
			return 0, 0, fmt.Errorf("End is past the end of the video (%s).", formatCutClock(duration))
		}
	}
	if start >= end {
		return 0, 0, errors.New("Start must be before End.")
	}
	return start, end, nil
}

// parseCutTime converts a typed time into seconds. It accepts plain seconds
// (90, 90.5), MM:SS (1:30, 1:30.5) and HH:MM:SS (00:01:30).
func parseCutTime(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty time")
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, errors.New("too many parts")
	}
	total := 0.0
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return 0, errors.New("empty part")
		}
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return 0, errors.New("not a number")
		}
		last := i == len(parts)-1
		if !last && v != math.Trunc(v) {
			return 0, errors.New("fraction in hours or minutes")
		}
		if len(parts) > 1 && v >= 60 && (last || i > 0) {
			return 0, errors.New("minutes or seconds out of range")
		}
		switch len(parts) - 1 - i {
		case 0:
			total += v
		case 1:
			total += v * 60
		case 2:
			total += v * 3600
		}
	}
	return total, nil
}

// formatCutClock formats seconds as HH:MM:SS, with a fractional part when the
// value is not a whole second.
func formatCutClock(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	ms := int64(math.Round(seconds * 1000))
	whole := ms / 1000
	frac := ms % 1000
	out := fmt.Sprintf("%02d:%02d:%02d", whole/3600, (whole%3600)/60, whole%60)
	if frac > 0 {
		out += "." + strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	}
	return out
}

// formatClipLength prints a clip length: short clips in seconds, longer ones
// as a clock value.
func formatClipLength(seconds float64) string {
	if seconds < 60 {
		return fmt.Sprintf("%.1f s", seconds)
	}
	return formatCutClock(seconds)
}

// knownCutExt reports whether ext is a video file extension that FFmpeg can
// mux a copied clip into.
func knownCutExt(ext string) bool {
	return videoExtensions[strings.ToLower(ext)]
}

// sourceCutExt is the container extension a cut keeps by default: the input's
// own extension, or .mp4 when it has none.
func sourceCutExt(inputPath string) string {
	ext := strings.ToLower(filepath.Ext(inputPath))
	if ext == "" || ext == "." {
		return ".mp4"
	}
	return ext
}

// autoCutOutputPath is the default output for a cut: <name>_cut.<ext> beside
// the source video.
func autoCutOutputPath(inputPath string) string {
	base := filepath.Base(inputPath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" {
		name = "video"
	}
	return filepath.Join(filepath.Dir(inputPath), name+"_cut"+sourceCutExt(inputPath))
}

// normalizeCutOutputExt appends sourceExt when the typed path has no video
// file extension.
func normalizeCutOutputExt(path, sourceExt string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if knownCutExt(filepath.Ext(path)) {
		return path
	}
	if !knownCutExt(sourceExt) {
		sourceExt = ".mp4"
	}
	return strings.TrimSuffix(path, ".") + sourceExt
}
