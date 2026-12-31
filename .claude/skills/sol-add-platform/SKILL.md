---
name: sol-add-platform
description: Add or change support for an operating system in Sleep-On-LAN, in particular macOS (darwin). Use when asked for a new GOOS or GOARCH, a macOS release, or changes to a sleeper_<goos>.go file. Includes the macOS facts already researched and what cannot be verified without a Mac.
---

# Add a platform

1. Create `src/sleeper_<goos>.go` with the symbols of the platform contract in `ARCHITECTURE.md`. Set `conf.Commands`, not the global `configuration`.
2. Leave the listeners and the other platforms' files alone.
3. Vet and build every platform and architecture, then follow `sol-verify`.
4. Makefile: add `<goos>_<goarch>` to `PLATFORMS`, and a new system to the loop in `lint`. Every system except Linux is released as an archive and needs a `resources/script/<goos>/` folder with at least one file.
5. README: configuration paths, default command. INSTALL.md: supported systems, installation as a service. Also update the program description in `sol.go` and the comments in `constants.go`.

# macOS (darwin)

Implemented in `sleeper_darwin.go`, based on draft PR #54 by Wael Nasreddine (kalbasit). Experimental: sleep is not confirmed on a real Mac (issue #78), and the maintainer has none. The Makefile builds and packages it.

## Design

- Same shape as `sleeper_linux.go`; `external` and `shell` commands only.
- One default command, `sleep`: `/usr/bin/pmset sleepnow`. The absolute path avoids depending on the service's `PATH`.
- Configuration paths: the same two `/etc` files as Linux.
- Targets: `darwin/arm64` and `darwin/amd64`.

## Facts

| Topic | Finding | Source |
| --- | --- | --- |
| `pmset sleepnow` | Reported to work without root; the manual requires root only to change settings | Forum reports, manual. Not tested |
| UDP port 9 | Since macOS 10.14, unprivileged processes can bind ports below 1024 on the wildcard address, which this daemon uses | Apple developer forums. Not tested |
| Local network privacy (macOS 15+) | Receiving UDP broadcasts needs permission. launchd **daemons**, root processes and tools run from Terminal or SSH are exempt; launchd **agents** are not | Apple TN3179 |
| Minimum version | Go 1.26: macOS 12. Go 1.27: macOS 13 | Go release notes |

Consequence: `resources/script/darwin/sleep-on-lan.plist` is a LaunchDaemon for `/Library/LaunchDaemons`, not a LaunchAgent. Its root rights also cover `/state/ip/:ip`, which uses privileged ping.

Mentioned in INSTALL.md from general knowledge, still to be confirmed on a Mac:

- "Private Wi-Fi Address" changes the MAC the network sees; the address printed at startup is the one to reverse.
- A downloaded, un-notarised binary is quarantined by Gatekeeper (`xattr -d com.apple.quarantine sol`).
- The application firewall may block incoming connections.

## Verifying without a Mac

- **From Linux:** `GOOS=darwin go vet .` and builds for both architectures.
- **On a GitHub Actions macOS runner:** the `macos` job of `.github/workflows/verify.yml` runs the smoke test and starts the launchd daemon on Apple Silicon and Intel. It only runs for release tags and when the `CI` workflow is started by hand (`gh workflow run ci.yml --ref <branch>`), not on pushes and pull requests. Keep its commands harmless, never `pmset sleepnow`.
- **Only on a real Mac:** the machine actually sleeps, stays asleep, and wakes again; a broadcast from another machine arrives; the LaunchDaemon starts at boot. Ask the people on #78 and #54, and keep it labelled experimental until one of them confirms.
