Prebuilt binaries for Windows, Linux, and macOS (amd64 and arm64).

| OS | amd64 | arm64 |
| --- | --- | --- |
| Windows | `tencode-@@VERSION@@-windows-amd64.exe` | `tencode-@@VERSION@@-windows-arm64.exe` |
| Linux | `tencode-@@VERSION@@-linux-amd64` | `tencode-@@VERSION@@-linux-arm64` |
| macOS | `tencode-@@VERSION@@-darwin-amd64` | `tencode-@@VERSION@@-darwin-arm64` |

`SHA256SUMS.txt` holds the SHA-256 checksum for each file.

## First run

- **Windows:** SmartScreen may warn that the publisher is unknown because
  the binaries are not signed. Select **More info** → **Run anyway**.
- **macOS:** Gatekeeper may block the binary because it is not signed.
  Right-click the file and select **Open**, or run
  `xattr -d com.apple.quarantine <file>`.
- **Linux and macOS:** Run `chmod +x <file>` before the first start.
- Rename the file to `tencode.exe` on Windows or `tencode` on Linux and
  macOS to use the commands in the README as shown.

## Check the version

Run `tencode.exe --version` on Windows or `./tencode --version` on Linux and
macOS. It prints `T-encode @@VERSION@@`. Run with `--help` to see the keys,
the cut rules, and the encode defaults.

## Requirements

FFmpeg and `ffprobe` must be on `PATH` or in the folder that holds the
T-encode program. See the
[README](https://github.com/DrxvenBSD/tencode#requirements) for details and
install commands.

## Check the download

Compare the SHA-256 hash of your file with its line in `SHA256SUMS.txt`:

- Linux: `sha256sum <file>`
- macOS: `shasum -a 256 <file>`
- Windows (PowerShell): `Get-FileHash <file> -Algorithm SHA256`
