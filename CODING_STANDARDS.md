# Coding standards

Judgement calls for review. Anything a tool can decide lives in `make check` instead.

## Tests

**A regression test is seen red.** A test added for a bug comes with evidence it fails without the
fix — the failure output in the PR, or a note of how the fix was disabled and what failed. A test
that only ever ran green may pass for the wrong reason: an assertion that cannot fail, a message
the component ignores, a command that never ran.

**Bubble Tea commands run through `uitest.Settle`.** A test that calls a returned `tea.Cmd` inline
drops whatever that command would have delivered later — goeditor's signal listener blocks until
the editor signals, so inline it loses the signal. `internal/ui/uitest` runs commands the way the
runtime does; a hand-rolled loop over `cmd()` in a UI test is a finding.

## Layout

**A new screen joins the layout sweep.** Screens and overlays get an entry in `screens()`
(`internal/app/screens_test.go`), filled with long data and loaded, not in its loading state.
The test only notices a missing overlay field, not a new panel or step inside one.

**Rows that depend on data are clipped to their width.** Names, paths and errors that wrap or
overrun push the frame past the terminal.

## Persisted files

**A file is machine-owned or user-owned, never both** (see
`docs/adr/0002-single-active-instance-takeover.md`).
