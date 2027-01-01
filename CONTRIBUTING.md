# Contributing to T-encode

Thanks for wanting to help. Bug reports, ideas, and pull requests are all
welcome.

## Report bugs and ask for features

Open an issue on GitHub. Use the issue form that fits, and fill in what you
can. For bugs, tell us what you did, what you expected, and what happened.
Your operating system, terminal, and FFmpeg version (`ffmpeg -version`) help
a lot.

## Work on the code

You need Go 1.26 or newer. FFmpeg (`ffmpeg` and `ffprobe`) is needed to run
the app.

```sh
go build -o tencode.exe .   # Windows
go build -o tencode .       # Linux / macOS
go test ./...
gofmt -l .
```

A source build reports `dev` for `--version`. Releases are built by
`.github/workflows/release.yml` when a `v*` tag is pushed. The workflow sets
the version from the tag with `-ldflags "-X main.version=<tag>"`.

A few things to keep in mind:

- The interface is keyboard-only (no mouse). Keep new actions on keys, and
  document them in `README.md` and the `--help` text in `main.go`.
- The layout target is a 64×20 terminal. Check that your screen still fits
  after a layout change.
- Update `README.md` when you change settings or files on disk.
- Keep pull requests small and focused.

## Commit messages

Write a short first line in the imperative mood, then say why the change is
needed.
