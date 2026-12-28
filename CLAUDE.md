# Sleep-On-LAN

Small Go daemon that puts its host to sleep (or runs any configured command) when it receives a Wake-on-LAN packet carrying the host's **reversed** MAC address, or an HTTP GET. Ships for Linux and Windows. macOS support is experimental: it builds, but sleep has not been confirmed on a real Mac (issue #78), and the Makefile does not package it yet.

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing behaviour: it covers the flow, the platform contract and the known defects.

## Layout

- `src/`: the whole program, one flat `package main`. The Go module root is `src/`, not the repository root.
- `resources/configuration/`: sample JSON files. `default/sol-basic-configuration.json` ships in the release as `sol.json`; the `dev/*.HS-*` files are deliberately invalid.
- `resources/script/`: Windows service scripts (NSSM) and the macOS launchd file.
- `.github/`: macOS workflow and the smoke test it runs.
- `bin/`: build output, git-ignored.

## Commands

Run from `src/`:

```bash
go build -o /tmp/sol .                      # local build
for os in linux windows darwin; do GOOS=$os go vet . ; done   # every platform, not only yours
gofmt -l .                                  # must print nothing
go test .                                   # never executes a real command
```

Unit tests (`go test .`) must never reach platform code: give `NewDaemon` a fake `Runner`. Keep argument parsing out of `init()`: it would reject the flags `go test` passes. CI covers macOS only (`.github/workflows/macos.yml`). To check behaviour, use the `sol-verify` skill.

## Safety

**The default command suspends the machine.** Never start the daemon without a `-c` file that replaces `Commands` with something harmless such as `true`, and never call `/sleep` on a daemon using the defaults.

## Conventions

- Platform code lives only in `sleeper_<goos>.go`. Shared files must compile on every target.
- No new global state: configuration and runtime state belong to `Daemon`. Listeners return errors, only `main` chooses the exit code.
- Log with `logger.Infof` and friends, wrapping values in `colorer.Green/Red/Yellow`. Existing calls concatenate strings; prefer format verbs in new code, since a `%` in a concatenated value corrupts the line.
- JSON decoding uses `DisallowUnknownFields`. Adding a configuration field is safe; renaming or removing one stops existing users' daemons at startup.
- Document user-visible changes in `README.md`, in the same commit.

## Build and release traps

The release procedure is in the README. What it does not say:

- The Makefile uses `.ONESHELL` without `set -e`, so **`make install` succeeds even when a target fails to compile**. `make distribution` can then package a stale binary from `$GOPATH/bin`. Read the output, or check binary timestamps.
- `make install` cross-compiles with `go install`, which refuses to run when `GOBIN` is set. Unset it first.
- `make install` starts with `make clean`, which deletes `bin/`.
- `make conf` is broken: it copies a misspelled filename (`developement`).
- The version is written once, in the Makefile (`VERSION`, `VERSION_LABEL`), and injected with `-X` into `github.com/SR-G/sul`. A plain `go build` reports `dev`. A wrong `-X` path is silently ignored: check `sol --version` after changing it.
- The minimum OS version follows the Go toolchain: Go 1.26 needs macOS 12 or later, Go 1.27 needs macOS 13 or later.
