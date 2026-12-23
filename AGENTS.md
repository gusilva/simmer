# Simmer - iOS/Android Device Manager TUI

TUI application to list and manage iOS simulators and Android emulators on macOS.

## Commands

`make check` runs everything CI enforces, lint included; run it before pushing. The tree is
lint-clean, so a new finding is yours. `make` targets are the source of
truth for build, test, lint and the rest — read the `Makefile` rather than assembling commands.
`make hooks` installs the pre-commit hook.

- **Device tests:** `make check-device` exercises attached simulators, emulators and phones.
  Unit tests cannot reach the behaviour that breaks most here — access routes into app storage,
  whether a device ships sqlite3, what a given toybox build does. Add cases to
  `internal/device/integration_device_test.go` instead of writing a throwaway harness.
  Changing what is sent to a device (keyevents, intents, `TriggerDevMenu`) needs a case there.
  RN dev-menu or Metro problems on Android: `docs/android-dev-menu.md`.
- **Driving the TUI:** `scripts/tui-drive.sh` (usage in its header) for anything unit tests cannot
  reach — key decoding, rendering, timers. Its scratch config and View state keep your typing out of
  the user's files; `--resume` reopens their last view, `log` reads the TRACE log. `resize`
  changes the terminal size, and `-n b` drives a second instance.
- **Looking at one screen:** `make snapshot SCREEN=files W=86 H=24` prints it as text, with no
  device or terminal; prefer it to a throwaway test.
- **GitHub issues:** `gh issue view <n> --comments` prints only the comments, so it prints
  nothing for an issue without any. Leave the flag off to read the body.

## Architecture & Tech Stack

- **Framework:** Bubble Tea v2 (Elm Architecture: Model, Update, View)
- **Styling:** Lip Gloss v2
- **Components:** Bubbles v2
- **External Tools:**
    - iOS: `xcrun simctl list --json`
    - Android: `adb devices -l` and `emulator -list-avds`

## Reference

- **Review rules:** `CODING_STANDARDS.md` — read before reviewing, or adding a screen or a
  persisted file.
- **Domain terms:** `CONTEXT.md` — read before naming a new concept, and extend it when one lands.
- **Decisions:** `docs/adr/` — read before changing project resolution, persistence, or device
  routing; these are settled, not open.
- **Headless mode:** `docs/headless.md` — the full command surface and its per-platform behaviour.

## Development Guidelines

### Bubble Tea v2 Patterns
- Use `tea.KeyPressMsg` for key events (not `tea.KeyMsg`).
- Terminal features (AltScreen, Mouse) are declared in `View()`.
- Use `charm.land/` import paths for the Charm stack.

### Go Patterns
- **Concurrency:** Fetch iOS and Android lists concurrently using Goroutines and Channels/Context.
- **Error Handling:** Wrap errors with context (`fmt.Errorf("context: %w", err)`).
- **Interfaces:** Keep interfaces small and focused.
- **Testing:** Use table-driven tests for logic (parsing command output).
