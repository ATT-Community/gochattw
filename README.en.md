# gochattw

[![ci](https://github.com/ATT-Community/gochattw/actions/workflows/ci.yml/badge.svg)](https://github.com/ATT-Community/gochattw/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/ATT-Community/gochattw)](https://github.com/ATT-Community/gochattw/releases/latest)
[![license](https://img.shields.io/github/license/ATT-Community/gochattw)](LICENSE)

[Português](README.md) · **English**

A universal Twitch chat client for the terminal, written in pure Go (zero
dependencies). It reads and sends messages on **any channel**, on **several
channels at once**, with a full-screen **TUI** and a scriptable **CLI** — using
the token that is already logged in on your browser, with no app to register and
no token to paste.

Maintained by [ATT-Community](https://github.com/ATT-Community).

## Installation

### Script (Linux/macOS)

Downloads the binary from the latest release, no Go required:

```sh
curl -fsSL https://raw.githubusercontent.com/ATT-Community/gochattw/main/install.sh | sh
```

It installs into `/usr/local/bin` when possible, otherwise into `~/.local/bin`.
To customize:

```sh
GOCHATTW_VERSION=v1.5.1 ./install.sh          # specific version
GOCHATTW_BIN="$HOME/bin" ./install.sh         # custom destination
```

### Prebuilt binary

Grab the file for your platform from
[releases](https://github.com/ATT-Community/gochattw/releases/latest):

| system | architecture | file |
|---|---|---|
| Linux | x86_64 | `gochattw_<version>_linux_amd64.tar.gz` |
| Linux | arm64 | `gochattw_<version>_linux_arm64.tar.gz` |
| macOS | Intel | `gochattw_<version>_darwin_amd64.tar.gz` |
| macOS | Apple Silicon | `gochattw_<version>_darwin_arm64.tar.gz` |
| Windows | x86_64 | `gochattw_<version>_windows_amd64.zip` |

```sh
tar -xzf gochattw_*_linux_amd64.tar.gz
sudo mv gochattw /usr/local/bin/
gochattw version
```

On Windows, unzip the `.zip` and put `gochattw.exe` somewhere on your `PATH`
(or just run it from that folder). Verify the checksums if you want:

```sh
sha256sum -c checksums.txt --ignore-missing
```

### Via Go

```sh
go install github.com/ATT-Community/gochattw@latest
```

Requires Go 1.22+. The binary lands in `$(go env GOPATH)/bin`.

### From source

```sh
git clone git@github.com:ATT-Community/gochattw.git
cd gochattw
make build          # produces ./gochattw
# or: go build -o gochattw .
```

### Updating

The script and `go install` always fetch the latest version — just run them
again:

```sh
curl -fsSL https://raw.githubusercontent.com/ATT-Community/gochattw/main/install.sh | sh
gochattw version
```

If you installed a binary manually, grab the new file from
[releases](https://github.com/ATT-Community/gochattw/releases/latest) and
replace the executable.

## Two interfaces

**TUI** — full screen, history plus an input line at the bottom:

```sh
./gochattw tui ana_claudiaofic
./gochattw tui gaules xqc        # several channels on the same screen
./gochattw xqc tui               # free-form syntax
```

- `Enter` sends to the active channel, `Backspace` erases, `Ctrl+C` quits
- uses the terminal alternate screen (keeps your scrollback clean)
- resizes with the window
- `/join`, `/part`, `/to`, `/channel`, `/channels`, `/help`, `/quit`

Calling the channel alone already opens the chat — TUI on a real terminal, line
mode on a pipe/script:

```sh
./gochattw ana_claudiaofic
```

**CLI** — line mode, friendly to pipes and redirection:

```sh
./gochattw chat ana_claudiaofic
./gochattw watch gaules
echo "hi" | ./gochattw gaules send
```

## Login (pulled from your browser)

```sh
./gochattw auth                 # auto: Firefox, Brave, Chrome, Chromium, Edge, Vivaldi
./gochattw auth -from firefox
./gochattw auth -from brave
./gochattw auth -device         # alternative: device code (needs TWITCH_CLIENT_ID)
```

The command reads the `auth-token` cookie from the profile and saves it to
`~/.config/gochattw/token.json` (mode `0600`).

> Chromium cookies are decrypted with the v10/v11 scheme (system keyring or the
> classic key). Firefox cookies are plain text. On Windows, Chromium cookies use
> DPAPI — use Firefox or `-device` instead.

## Quick syntax

```sh
./gochattw <streamer>                     # opens the chat (TUI)
./gochattw <streamer> send "message"      # sends to the chat
./gochattw <streamer> read                # chat in line mode
./gochattw <streamer> tui                 # full-screen chat
./gochattw <streamer> watch               # read only
./gochattw <streamer> live                # live status
./gochattw <streamer> monitor "notice"    # watches and alerts when the stream goes live
```

Examples:

```sh
./gochattw ana_claudiaofic send "hey boss"
./gochattw xqc tui
echo "hi" | ./gochattw gaules send
./gochattw gaules send "hi" -dry-run      # simulate, do not send
./gochattw gaules live -json
./gochattw gaules monitor "live now: {{title}}" -interval 60s
```

## Status and one-off messages

```sh
./gochattw check gaules
./gochattw check gaules -json
./gochattw send "let's go" -channel gaules
./gochattw send "let's go" -channel gaules -helix
```

## How it works

- **Chat**: Twitch IRC over TLS (`irc.chat.twitch.tv:6697`). `JOIN` is only sent
  after `CAP ACK` — without that an authenticated account connects but receives
  no messages.
- **Browser token**: the `auth-token` cookie (Firefox: `cookies.sqlite`;
  Chromium: `Cookies`/`Network/Cookies` + AES-CBC v10/v11).
- **Status**: Helix API when `TWITCH_CLIENT_ID`/`SECRET` are set; otherwise the
  public GraphQL API, with no app required.
- **Rate limit**: 20 messages/30s per account and no repeated message (Twitch
  drops duplicates) — implemented in `limiter.go`.

## Layout

| file | role |
|---|---|
| `main.go` | CLI and help |
| `router.go` | `<streamer> <action>` syntax |
| `commands.go` | auth, check, send, watch, monitor |
| `tui.go` | full-screen interface |
| `chat.go` | interactive chat in line mode |
| `irc.go` | IRC/TLS client, IRCv3 parser, handshake |
| `browser.go` | cookie extraction and decryption |
| `gql.go` | status through public GraphQL |
| `helix.go` | Helix API client |
| `auth.go` | OAuth (device code, refresh, app token) |
| `config.go` | env/.env and token.json |
| `limiter.go` | chat rate limit |
| `term.go` | terminal colors |

## Contributing

Sending code? Read [CONTRIBUTING.md](CONTRIBUTING.md) — setup, standards, tests
and the step-by-step to add a new action.

## Development

```sh
make test     # go test ./...
make vet      # go vet ./...
make fmt      # gofmt -w .
make build
```

## Limitations

- The TUI depends on `stty`: Linux/macOS. On Windows, use line mode/CLI.
- Offline channels still have chat: you can read and send as usual.
- Respect Twitch chat rules (no spam/flood). The limit is enforced, but bans for
  behavior are on whoever uses it.

## Security

`token.json` is equivalent to your session — do not commit it, do not share it.
`.gitignore` already covers `.env` and `token.json`.

## License

MIT © 2026 [ATT-Community](https://github.com/ATT-Community). See [LICENSE](LICENSE).
