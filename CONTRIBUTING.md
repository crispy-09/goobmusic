# Contributing

GoobMusic is one person's hobby project. Issues and pull requests are welcome, but there is no promise of review
time or that a change will be taken; for anything large, open an issue first to ask.

## Building and testing

GoobKit has to sit next to this folder as `../GoobKit` (https://github.com/crispy-09/goobkit). Then see
*Building for development* in `README.md`: in short, `go test -tags goobdev ./...` (Linux with GTK 3:
`-tags "goobdev gtk3"`) and `wails3 build`, run against the bundled mock server
(`go run ./tools/mockserver`, login `test` / `test-password`).

## What matters

- **Test against the mock server**, never a real account, and put no personal data (server addresses, logins, song
  lists, screenshots of a real library) in issues, commits or screenshots.
- Never log or show a URL that carries the Subsonic login.
- Every new feature gets its own switch in Settings; nothing debug-only stays in the UI.
- The window follows GoobKit's tokens and frame, works in WebKitGTK as well as on macOS, and keeps the layout
  rules in `AGENTS.md` (sidebar is the library only, playing lives in the transport bar, and so on).
- Update `README.md` in place when behaviour changes, and say in the pull request what you tested and on which
  system.

By contributing you agree that your contribution is licensed under the MIT licence in `LICENSE`.
