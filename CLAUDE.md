# Sleep-On-LAN

Small Go daemon that puts its host to sleep (or runs any configured command) when it receives a Wake-on-LAN packet carrying the host's **reversed** MAC address, or an HTTP GET. Ships for Linux and Windows. macOS support is experimental: it is built and released, but sleep has not been confirmed on a real Mac (issue #78).

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing behaviour: it covers the flow, the platform contract and the known defects.

## Layout

- `src/`: the whole program, one flat `package main`. The Go module root is `src/`, not the repository root.
- `resources/configuration/`: sample JSON files. `default/sol-basic-configuration.json` ships in the Windows and macOS archives as `sol.json`; the `dev/*.HS-*` files are deliberately invalid.
- `resources/script/<goos>/`: Windows service files (`nssm/` scripts, `winsw/` configuration) and the macOS launchd file. Everything in these folders ships in the archives.
- `.github/`: CI, CodeQL and release workflows, and the scripts they run (smoke test, release notes). `verify.yml` holds the Linux and macOS checks shared by CI and release.
- `bin/`, `distribution/`: build output, git-ignored.

## Commands

Run from `src/`:

```bash
go build -o /tmp/sol .                      # local build
for os in linux windows darwin; do GOOS=$os go vet . ; done   # every platform, not only yours
gofmt -l .                                  # must print nothing
go test .                                   # never executes a real command
```

Unit tests (`go test .`) must never reach platform code: give `NewDaemon` a fake `Runner`. Keep argument parsing out of `init()`: it would reject the flags `go test` passes. CI runs the tests on Linux (with `-race`), and on macOS only for release tags and manual runs of the `CI` workflow; Windows is only vetted and cross-compiled, except the `windows7` archives, which are also started. To check behaviour, use the `sol-verify` skill.

## Safety

**The default command suspends the machine.** Never start the daemon without a `-c` file that replaces `Commands` with something harmless such as `true`, and never call `/sleep` on a daemon using the defaults.

## Conventions

- Platform code lives only in `sleeper_<goos>.go`. Shared files must compile on every target.
- No new global state: configuration and runtime state belong to `Daemon`. Listeners return errors, only `main` chooses the exit code.
- Log with `logger.Infof` and friends, wrapping values in `colorer.Green/Red/Yellow`. Existing calls concatenate strings; prefer format verbs in new code, since a `%` in a concatenated value corrupts the line.
- JSON decoding uses `DisallowUnknownFields`. Adding a configuration field is safe; renaming or removing one stops existing users' daemons at startup.
- Document user-visible changes in `README.md` (features, configuration), `INSTALL.md` (installation by system) or `USAGES.md` (examples with other programs), and in the current section of `CHANGELOG.md`, in the same commit.

## Build and release traps

The release procedure is in the README. What it does not say:

- Pushing a `v*.*.*` tag publishes a GitHub release (`release.yml`). It fails if the tag differs from `make get-version`, or if `CHANGELOG.md` has no section for the version. The section becomes the release description. The files published are the ones built and tested by `verify.yml` (`distribution` artifact, only kept with its `macos` input): never build them again in `release.yml`.
- The Makefile uses `.ONESHELL`: a recipe only stops on a failing line because of `.SHELLFLAGS := -ec`. Keep it, otherwise failed builds go unnoticed.
- `make build`, `run`, `version`, `install` and `distribution` all start with `make clean`, which deletes `bin/` and `distribution/`.
- Released platforms are listed once, in `PLATFORMS`. `make distribution` creates `sol-<os>-<arch>` for each: a bare binary for Linux, an archive (`.zip` for Windows, `.tar.gz` for macOS) with the binary, `sol.json` and the scripts for the others.
- `windows7_*` in `PLATFORMS` is not a GOOS: it is `GOOS=windows` built from the same source with go-legacy-win7, a third-party patched Go, since official Go needs Windows 10. The version and its SHA-256 are pinned in the Makefile, and the toolchain is kept in `.cache/` (CI only caches its `GOCACHE`, `.cache/go-build-legacy`). Keep its own `GOCACHE` (both toolchains may report the same version and would share objects) and `GOTOOLCHAIN=local` (otherwise an official Go may replace it). It has never been run on a real Windows 7: CI only checks the declared Windows version (6.1) and starts it on a recent Windows. If `go.mod` requires a newer Go than this toolchain, the build fails.
- `make run` uses the default commands: calling `/sleep` on it suspends the machine.
- The version is written once, in the Makefile (`VERSION`, `VERSION_LABEL`), and injected with `-X` into `github.com/SR-G/sul`. A plain `go build` reports `dev`. A wrong `-X` path is silently ignored: check `sol --version` after changing it.
- The minimum OS version follows the Go toolchain: Go 1.26 needs macOS 12 or later, Go 1.27 needs macOS 13 or later.
