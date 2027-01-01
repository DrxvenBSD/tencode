package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	minVideoKbps     = 50.0
	goalSafetyMargin = 0.95
	kbitsPerMB       = 8192.0
	bytesPerMB       = 1024 * 1024
	maxGoalMB        = 1000000.0
)

var (
	formatOptions       = []string{"mp4", "mkv", "webm"}
	scaleOptions        = []string{"original", "1080p", "720p", "480p"}
	audioBitrateOptions = []string{"128k", "96k", "64k", "mute"}
)

// EncoderOption describes one video encoder that T-encode can offer.
type EncoderOption struct {
	Name     string
	Label    string
	Codec    string // h264, hevc or vp9
	CPU      bool   // two-pass capable desktop CPU encoder
	Hardware bool   // GPU encoder that must be probed on this machine
	Formats  []string
}

// EncoderCatalog contains the encoders available in the installed FFmpeg build.
type EncoderCatalog struct {
	Encoders  []EncoderOption
	Available map[string]bool
}

// knownEncoders is ordered: CPU encoders first, then GPU encoders, then WebM VP9.
var knownEncoders = []EncoderOption{
	{Name: "libx264", Label: "libx264 (CPU · H.264)", Codec: "h264", CPU: true, Formats: []string{"mp4", "mkv"}},
	{Name: "libx265", Label: "libx265 (CPU · H.265)", Codec: "hevc", CPU: true, Formats: []string{"mp4", "mkv"}},
	{Name: "h264_nvenc", Label: "h264_nvenc (NVIDIA GPU)", Codec: "h264", Hardware: true, Formats: []string{"mp4", "mkv"}},
	{Name: "hevc_nvenc", Label: "hevc_nvenc (NVIDIA GPU)", Codec: "hevc", Hardware: true, Formats: []string{"mp4", "mkv"}},
	{Name: "h264_amf", Label: "h264_amf (AMD GPU)", Codec: "h264", Hardware: true, Formats: []string{"mp4", "mkv"}},
	{Name: "h264_qsv", Label: "h264_qsv (Intel QSV)", Codec: "h264", Hardware: true, Formats: []string{"mp4", "mkv"}},
	{Name: "h264_videotoolbox", Label: "h264_videotoolbox (Apple)", Codec: "h264", Hardware: true, Formats: []string{"mp4", "mkv"}},
	{Name: "libvpx-vp9", Label: "libvpx-vp9 (CPU · VP9)", Codec: "vp9", Formats: []string{"webm", "mkv"}},
}

func knownEncoder(name string) (EncoderOption, bool) {
	for _, enc := range knownEncoders {
		if enc.Name == name {
			return enc, true
		}
	}
	return EncoderOption{}, false
}

func catalogFromAvailable(available map[string]bool) EncoderCatalog {
	catalog := EncoderCatalog{Available: available}
	for _, enc := range knownEncoders {
		if available[enc.Name] {
			catalog.Encoders = append(catalog.Encoders, enc)
		}
	}
	return catalog
}

// EncodersForFormat returns the available encoders that can write format.
func (c EncoderCatalog) EncodersForFormat(format string) []EncoderOption {
	var out []EncoderOption
	for _, enc := range c.Encoders {
		for _, f := range enc.Formats {
			if f == format {
				out = append(out, enc)
				break
			}
		}
	}
	return out
}

// detectEncoders asks FFmpeg which encoders its build includes.
func detectEncoders() (EncoderCatalog, error) {
	cmd := exec.Command(ffmpegBinary(), "-hide_banner", "-encoders")
	out, err := cmd.Output()
	if err != nil {
		return EncoderCatalog{}, fmt.Errorf("could not list FFmpeg encoders: %w", err)
	}
	available := parseEncoderList(string(out))
	catalog := catalogFromAvailable(available)
	if len(catalog.Encoders) == 0 {
		return catalog, errors.New("this FFmpeg build has none of the supported video encoders (libx264, libx265, NVENC, AMF, QSV, VideoToolbox or libvpx-vp9)")
	}
	return catalog, nil
}

// hardwareProbeTimeout bounds each startup probe so a broken GPU driver can
// never stall the app for long.
const hardwareProbeTimeout = 5 * time.Second

// probeHardwareEncoders removes GPU encoders from catalog that cannot start on
// this machine. CPU encoders are left untouched.
func probeHardwareEncoders(catalog EncoderCatalog) EncoderCatalog {
	return filterHardwareEncoders(catalog, probeHardwareEncoder)
}

// filterHardwareEncoders probes hardware encoders in parallel and keeps the
// usable ones in their original order.
func filterHardwareEncoders(catalog EncoderCatalog, usable func(EncoderOption) bool) EncoderCatalog {
	results := make([]bool, len(catalog.Encoders))
	var wg sync.WaitGroup
	for i, enc := range catalog.Encoders {
		if !enc.Hardware {
			results[i] = true
			continue
		}
		wg.Add(1)
		go func(i int, enc EncoderOption) {
			defer wg.Done()
			results[i] = usable(enc)
		}(i, enc)
	}
	wg.Wait()

	kept := make([]EncoderOption, 0, len(catalog.Encoders))
	for i, enc := range catalog.Encoders {
		if results[i] {
			kept = append(kept, enc)
		}
	}
	catalog.Encoders = kept
	return catalog
}

// probeHardwareEncoder runs a tiny encode with the same quality flags T-encode
// uses, and reports whether the encoder initialized and produced frames.
func probeHardwareEncoder(enc EncoderOption) bool {
	rateArgs, err := (EncodePlan{Encoder: enc}).videoRateArgs()
	if err != nil {
		return false
	}
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30",
		"-frames:v", "8",
		"-an",
		"-c:v", enc.Name,
	}
	args = append(args, rateArgs...)
	args = append(args, "-pix_fmt", "yuv420p", "-f", "null", nullDevice())

	ctx, cancel := context.WithTimeout(context.Background(), hardwareProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBinary(), args...)
	return cmd.Run() == nil
}

// parseEncoderList parses `ffmpeg -encoders` output into a set of encoder names.
func parseEncoderList(output string) map[string]bool {
	available := make(map[string]bool)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimRight(line, "\r"))
		if len(fields) < 2 || len(fields[0]) != 6 {
			continue
		}
		if !strings.ContainsRune("VAS", rune(fields[0][0])) {
			continue
		}
		available[fields[1]] = true
	}
	return available
}

// EncodeConfig is a complete, validated snapshot of one encode job.
type EncodeConfig struct {
	InputPath    string
	OutputPath   string
	Format       string
	Encoder      string
	GoalMB       float64 // 0 means constant-quality (CRF) mode
	Scale        string
	AudioBitrate string // 128k, 96k, 64k or mute
	TwoPass      bool
	Duration     float64
	HasAudio     bool
}

// BitratePlan is the result of the Goal Size calculation.
type BitratePlan struct {
	HasGoal      bool
	TargetMB     float64
	TotalKbps    float64
	AudioKbps    float64
	RawVideoKbps float64
	VideoKbps    int
	Clamped      bool
	Warning      string
}

// CalculateBitrate converts a goal size in MB into a video bitrate.
//
//	totalBitrateKbps = (targetSizeMB * 8192) / durationSeconds
//	videoBitrateKbps = (totalBitrateKbps - audioBitrateKbps) * 0.95
//
// The video bitrate is clamped to 50 kbps when the goal is too small.
func CalculateBitrate(targetMB, durationSec, audioKbps float64) BitratePlan {
	plan := BitratePlan{HasGoal: true, TargetMB: targetMB, AudioKbps: audioKbps}
	if targetMB <= 0 || targetMB > maxGoalMB || durationSec <= 0 || math.IsNaN(targetMB) || math.IsNaN(durationSec) {
		return plan
	}
	plan.TotalKbps = kbitsPerMB * targetMB / durationSec
	plan.RawVideoKbps = plan.TotalKbps - audioKbps
	video := plan.RawVideoKbps * goalSafetyMargin
	if video < minVideoKbps {
		plan.Clamped = true
		plan.VideoKbps = int(minVideoKbps)
		if plan.RawVideoKbps <= 0 {
			plan.Warning = "Goal size cannot cover the audio track. Video bitrate clamped to 50 kbps; the output will likely exceed the goal."
		} else {
			plan.Warning = "Goal too small for this duration. Video bitrate clamped to 50 kbps; the output may exceed the goal."
		}
		return plan
	}
	plan.VideoKbps = int(math.Round(video))
	if plan.VideoKbps < int(minVideoKbps) {
		plan.VideoKbps = int(minVideoKbps)
		plan.Clamped = true
		plan.Warning = "Goal too small for this duration. Video bitrate clamped to 50 kbps; the output may exceed the goal."
	}
	return plan
}

func audioOptionKbps(option string) int {
	switch option {
	case "128k":
		return 128
	case "96k":
		return 96
	case "64k":
		return 64
	default:
		return 0
	}
}

func audioOptionValid(option string) bool {
	for _, v := range audioBitrateOptions {
		if v == option {
			return true
		}
	}
	return false
}

// EncodePlan is a ready-to-run encode: arguments, pass layout and bitrate plan.
type EncodePlan struct {
	Config      EncodeConfig
	Encoder     EncoderOption
	Bitrate     BitratePlan
	UseTwoPass  bool
	Passes      int
	Weights     []float64
	AudioCodec  string
	ScaleFilter string
}

// MakePlan validates cfg against the available encoders and prepares its passes.
func MakePlan(cfg EncodeConfig, available map[string]bool) (EncodePlan, error) {
	format := strings.ToLower(strings.TrimSpace(cfg.Format))
	if !containsString(formatOptions, format) {
		return EncodePlan{}, fmt.Errorf("unsupported format %q", cfg.Format)
	}
	cfg.Format = format
	if cfg.GoalMB < 0 || math.IsNaN(cfg.GoalMB) || math.IsInf(cfg.GoalMB, 0) {
		return EncodePlan{}, errors.New("goal size must be a positive number of megabytes")
	}
	if cfg.GoalMB > maxGoalMB {
		return EncodePlan{}, fmt.Errorf("goal size is too large (maximum %s MB)", formatGoalLimit())
	}
	if cfg.Duration <= 0 || math.IsNaN(cfg.Duration) || math.IsInf(cfg.Duration, 0) {
		return EncodePlan{}, errors.New("the video duration is unknown, so bitrate and progress cannot be calculated")
	}
	if !containsString(scaleOptions, cfg.Scale) {
		return EncodePlan{}, fmt.Errorf("unsupported scale %q", cfg.Scale)
	}
	if !audioOptionValid(cfg.AudioBitrate) {
		return EncodePlan{}, fmt.Errorf("unsupported audio bitrate %q", cfg.AudioBitrate)
	}
	enc, ok := knownEncoder(cfg.Encoder)
	if !ok || !available[cfg.Encoder] {
		if format == "webm" {
			return EncodePlan{}, errors.New("WebM needs libvpx-vp9, but this FFmpeg build does not include it. Choose mp4 or mkv instead.")
		}
		return EncodePlan{}, errors.New("no supported video encoder is selected. Choose another Format or install FFmpeg with libx264 or libx265.")
	}
	if !containsString(enc.Formats, format) {
		return EncodePlan{}, fmt.Errorf("%s cannot write %s files. Choose mp4 or mkv, or pick libvpx-vp9 for webm.", enc.Name, format)
	}

	plan := EncodePlan{Config: cfg, Encoder: enc}

	filter, err := scaleFilterFor(cfg.Scale)
	if err != nil {
		return EncodePlan{}, err
	}
	plan.ScaleFilter = filter

	if cfg.GoalMB > 0 {
		audioKbps := 0.0
		if cfg.HasAudio && cfg.AudioBitrate != "mute" {
			audioKbps = float64(audioOptionKbps(cfg.AudioBitrate))
		}
		plan.Bitrate = CalculateBitrate(cfg.GoalMB, cfg.Duration, audioKbps)
	}

	if cfg.HasAudio && cfg.AudioBitrate != "mute" {
		switch format {
		case "webm":
			switch {
			case available["libopus"]:
				plan.AudioCodec = "libopus"
			case available["libvorbis"]:
				plan.AudioCodec = "libvorbis"
			default:
				return EncodePlan{}, errors.New("WebM audio needs libopus or libvorbis, but this FFmpeg build has neither. Choose mute or another format.")
			}
		default:
			if !available["aac"] {
				return EncodePlan{}, errors.New("this FFmpeg build has no AAC audio encoder. Choose mute or use an FFmpeg build with AAC support.")
			}
			plan.AudioCodec = "aac"
		}
	}

	plan.UseTwoPass = cfg.GoalMB > 0 && cfg.TwoPass && enc.CPU && (enc.Name == "libx264" || enc.Name == "libx265")
	if plan.UseTwoPass {
		plan.Passes = 2
		plan.Weights = []float64{0.35, 0.65}
	} else {
		plan.Passes = 1
		plan.Weights = []float64{1}
	}
	return plan, nil
}

func formatGoalLimit() string {
	return strconv.FormatFloat(maxGoalMB, 'f', -1, 64)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func scaleFilterFor(scale string) (string, error) {
	switch scale {
	case "original":
		return "", nil
	case "1080p", "720p", "480p":
		height := strings.TrimSuffix(scale, "p")
		// Keep the aspect ratio, never upscale, and keep the height even.
		return "scale=-2:'2*trunc(min(ih," + height + ")/2)'", nil
	default:
		return "", fmt.Errorf("unsupported scale %q", scale)
	}
}

// nullDevice returns the platform's null output device.
func nullDevice() string {
	if runtime.GOOS == "windows" {
		return "NUL"
	}
	return "/dev/null"
}

func muxerForFormat(format string) string {
	switch format {
	case "mp4":
		return "mp4"
	case "mkv":
		return "matroska"
	case "webm":
		return "webm"
	default:
		return format
	}
}

// qualityModeLabel is a short description of the constant-quality mode used
// when Goal Size is blank.
func qualityModeLabel(encoder string) string {
	switch encoder {
	case "libx264":
		return "CRF 23"
	case "libx265":
		return "CRF 28"
	case "libvpx-vp9":
		return "CRF 32"
	case "h264_nvenc", "hevc_nvenc":
		return "CQ 23"
	case "h264_amf":
		return "CQP 23"
	case "h264_qsv":
		return "ICQ 23"
	case "h264_videotoolbox":
		return "q 65"
	default:
		return "quality"
	}
}

// videoRateArgs returns the encoder-specific rate-control and preset flags.
func (p EncodePlan) videoRateArgs() ([]string, error) {
	hasGoal := p.Config.GoalMB > 0
	v := p.Bitrate.VideoKbps
	if v < int(minVideoKbps) {
		v = int(minVideoKbps)
	}
	bitrate := fmt.Sprintf("%dk", v)
	maxrate := fmt.Sprintf("%dk", v)
	bufsize := fmt.Sprintf("%dk", 2*v)

	switch p.Encoder.Name {
	case "libx264":
		if hasGoal {
			return []string{"-preset", "medium", "-b:v", bitrate}, nil
		}
		return []string{"-preset", "medium", "-crf", "23"}, nil
	case "libx265":
		if hasGoal {
			return []string{"-preset", "medium", "-b:v", bitrate}, nil
		}
		return []string{"-preset", "medium", "-crf", "28"}, nil
	case "libvpx-vp9":
		if hasGoal {
			return []string{"-deadline", "good", "-cpu-used", "2", "-row-mt", "1", "-b:v", bitrate, "-maxrate", maxrate, "-bufsize", bufsize}, nil
		}
		return []string{"-deadline", "good", "-cpu-used", "2", "-row-mt", "1", "-crf", "32", "-b:v", "0"}, nil
	case "h264_nvenc", "hevc_nvenc":
		if hasGoal {
			return []string{"-preset", "p4", "-rc", "vbr", "-b:v", bitrate, "-maxrate", maxrate, "-bufsize", bufsize}, nil
		}
		return []string{"-preset", "p4", "-rc", "vbr", "-cq", "23", "-b:v", "0"}, nil
	case "h264_amf":
		if hasGoal {
			return []string{"-quality", "balanced", "-rc", "vbr_peak", "-b:v", bitrate, "-maxrate", maxrate, "-bufsize", bufsize}, nil
		}
		return []string{"-quality", "balanced", "-rc", "cqp", "-qp_i", "23", "-qp_p", "23", "-qp_b", "23"}, nil
	case "h264_qsv":
		if hasGoal {
			return []string{"-preset", "medium", "-b:v", bitrate, "-maxrate", maxrate, "-bufsize", bufsize}, nil
		}
		return []string{"-preset", "medium", "-global_quality", "23"}, nil
	case "h264_videotoolbox":
		if hasGoal {
			return []string{"-b:v", bitrate, "-maxrate", maxrate, "-bufsize", bufsize, "-allow_sw", "1"}, nil
		}
		return []string{"-q:v", "65", "-allow_sw", "1"}, nil
	default:
		return nil, fmt.Errorf("no rate-control settings for encoder %q", p.Encoder.Name)
	}
}

// PassArgs builds the complete ffmpeg argument list for one pass.
// pass is 1-based. passlogPrefix is used only for two-pass encodes.
func (p EncodePlan) PassArgs(pass int, passlogPrefix, nullDev string) ([]string, error) {
	if pass < 1 || pass > p.Passes {
		return nil, fmt.Errorf("invalid pass %d of %d", pass, p.Passes)
	}
	if p.UseTwoPass && strings.TrimSpace(passlogPrefix) == "" {
		return nil, errors.New("missing 2-pass log path")
	}
	if nullDev == "" {
		nullDev = nullDevice()
	}
	cfg := p.Config
	pass1 := p.UseTwoPass && pass == 1

	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-nostdin",
		"-y",
		"-progress", "pipe:1",
		"-nostats",
		"-i", cfg.InputPath,
		"-map", "0:v:0",
	}
	if !pass1 {
		args = append(args, "-map", "0:a:0?")
	}
	if p.ScaleFilter != "" {
		args = append(args, "-vf", p.ScaleFilter)
	}
	args = append(args, "-c:v", cfg.Encoder)

	rateArgs, err := p.videoRateArgs()
	if err != nil {
		return nil, err
	}
	args = append(args, rateArgs...)
	args = append(args, "-pix_fmt", "yuv420p")

	if p.UseTwoPass {
		// Qualify the options for video: newer FFmpeg applies a plain -pass to
		// every output stream, and the audio encoder then fails to open a pass log.
		args = append(args, "-pass:v", strconv.Itoa(pass), "-passlogfile:v", passlogPrefix)
	}

	if pass1 {
		args = append(args, "-an", "-f", "null", nullDev)
		return args, nil
	}

	if p.AudioCodec == "" {
		args = append(args, "-an")
	} else {
		args = append(args, "-c:a", p.AudioCodec, "-b:a", cfg.AudioBitrate)
	}

	if cfg.Format == "mp4" {
		if p.Encoder.Codec == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-f", muxerForFormat(cfg.Format), cfg.OutputPath)
	return args, nil
}

// EncodeProgress is emitted while ffmpeg runs.
type EncodeProgress struct {
	Pass         int
	Passes       int
	OutTime      float64 // seconds of media encoded in the current pass
	Duration     float64
	Speed        float64 // 0 when FFmpeg reports N/A
	Fraction     float64 // overall weighted progress, 0..1
	PassComplete bool
}

// EncodeResult describes the final state of an encode.
type EncodeResult struct {
	Success        bool
	Canceled       bool
	Err            error
	Detail         string // last lines of ffmpeg stderr, for error display
	OutputPath     string
	OutputSize     int64
	OutputDuration float64 // probed length of a cut output in seconds; 0 when unknown
	Elapsed        time.Duration
	CleanupErr     error // set when a partial output could not be removed
}

// ExecuteEncode runs all passes of plan, reporting progress as it goes.
// On failure or cancellation it removes the partial output file.
func ExecuteEncode(ctx context.Context, plan EncodePlan, onProgress func(EncodeProgress)) EncodeResult {
	started := time.Now()
	res := EncodeResult{OutputPath: plan.Config.OutputPath}
	fail := func(pass int, err error, detail string) EncodeResult {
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

	if plan.Passes < 1 || len(plan.Weights) != plan.Passes {
		return fail(0, errors.New("invalid encode plan"), "")
	}

	passlog := ""
	if plan.UseTwoPass {
		dir, err := os.MkdirTemp("", "tencode-pass-*")
		if err != nil {
			return fail(0, fmt.Errorf("could not create a temporary folder for 2-pass logs: %w", err), "")
		}
		defer os.RemoveAll(dir)
		passlog = filepath.Join(dir, "ffmpeg2pass")
	}

	completed := 0.0
	for pass := 1; pass <= plan.Passes; pass++ {
		args, err := plan.PassArgs(pass, passlog, nullDevice())
		if err != nil {
			return fail(pass, err, "")
		}
		if onProgress != nil {
			onProgress(EncodeProgress{
				Pass:     pass,
				Passes:   plan.Passes,
				Duration: plan.Config.Duration,
				Fraction: clamp01(completed),
			})
		}
		weight := plan.Weights[pass-1]
		err, detail := runFFmpegPass(ctx, args, pass, plan.Passes, completed, weight, plan.Config.Duration, onProgress)
		if err != nil {
			msg := errors.New("ffmpeg could not finish the encode")
			if plan.Passes > 1 {
				msg = fmt.Errorf("ffmpeg failed on pass %d of %d", pass, plan.Passes)
			}
			if strings.TrimSpace(detail) == "" {
				detail = err.Error()
			}
			return fail(pass, msg, detail)
		}
		completed += weight
	}

	info, err := os.Stat(plan.Config.OutputPath)
	if err != nil {
		return fail(0, fmt.Errorf("the encode finished, but the output file could not be read: %w", err), "")
	}
	if info.IsDir() {
		return fail(0, errors.New("the encode finished, but the output path is a directory"), "")
	}

	res.Success = true
	res.OutputSize = info.Size()
	res.Elapsed = time.Since(started)
	if onProgress != nil {
		onProgress(EncodeProgress{
			Pass:         plan.Passes,
			Passes:       plan.Passes,
			OutTime:      plan.Config.Duration,
			Duration:     plan.Config.Duration,
			Fraction:     1,
			PassComplete: true,
		})
	}
	return res
}

type lineTail struct {
	max     int
	lines   []string
	lineMax int
}

func newLineTail(max int) *lineTail {
	return &lineTail{max: max, lineMax: 400}
}

func (t *lineTail) add(line string) {
	line = strings.TrimSpace(strings.TrimRight(line, "\r"))
	if line == "" {
		return
	}
	runes := []rune(line)
	if len(runes) > t.lineMax {
		line = string(runes[:t.lineMax]) + "…"
	}
	t.lines = append(t.lines, line)
	if len(t.lines) > t.max {
		t.lines = t.lines[len(t.lines)-t.max:]
	}
}

func (t *lineTail) String() string {
	return strings.Join(t.lines, "\n")
}

func runFFmpegPass(
	ctx context.Context,
	args []string,
	pass, passes int,
	completedWeight, weight float64,
	duration float64,
	onProgress func(EncodeProgress),
) (error, string) {
	cmd := exec.CommandContext(ctx, ffmpegBinary(), args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err, ""
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err, ""
	}
	if err := cmd.Start(); err != nil {
		return err, ""
	}

	tail := newLineTail(14)
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			tail.add(sc.Text())
		}
		_, _ = io.Copy(io.Discard, stderr)
	}()

	var (
		outTime float64
		speed   float64
	)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "out_time_us", "out_time_ms":
			// out_time_us is the modern key. Older FFmpeg builds call the
			// same microsecond value out_time_ms, so accept either.
			if us, err := strconv.ParseInt(val, 10, 64); err == nil && us >= 0 {
				outTime = float64(us) / 1e6
			}
		case "speed":
			speed = parseSpeed(val)
		case "progress":
			complete := val == "end"
			local := 0.0
			if duration > 0 {
				local = clamp01(outTime / duration)
			}
			if complete {
				local = 1
			}
			if onProgress != nil {
				onProgress(EncodeProgress{
					Pass:         pass,
					Passes:       passes,
					OutTime:      outTime,
					Duration:     duration,
					Speed:        speed,
					Fraction:     clamp01(completedWeight + weight*local),
					PassComplete: complete,
				})
			}
		}
	}
	_, _ = io.Copy(io.Discard, stdout)
	<-stderrDone

	waitErr := cmd.Wait()
	if waitErr != nil {
		if ctx.Err() != nil {
			return ctx.Err(), tail.String()
		}
		return waitErr, tail.String()
	}
	return nil, ""
}

func parseSpeed(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") {
		return 0
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "x"), "X")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return math.Max(0, math.Min(1, v))
}

// estimateRemaining estimates the time left for all remaining passes.
// During pass 1 of a 2-pass encode, the future pass is scaled by the weights.
func estimateRemaining(duration, outTime, speed float64, pass int, weights []float64) (time.Duration, bool) {
	if duration <= 0 || speed <= 0 || pass < 1 || pass > len(weights) || weights[pass-1] <= 0 {
		return 0, false
	}
	if math.IsNaN(speed) || math.IsInf(speed, 0) || math.IsNaN(duration) {
		return 0, false
	}
	remaining := math.Max(duration-outTime, 0)
	equivalent := remaining
	if pass < len(weights) {
		future := 0.0
		for i := pass; i < len(weights); i++ {
			future += weights[i]
		}
		equivalent += duration * future / weights[pass-1]
	}
	seconds := equivalent / speed
	if seconds < 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0, false
	}
	if seconds > 359999 { // 99:59:59
		seconds = 359999
	}
	return time.Duration(seconds * float64(time.Second)), true
}
