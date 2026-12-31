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
- Change the default settings for new videos.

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
