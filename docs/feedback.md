# Feedback for GoobKit, the contract and GoobBar

Things found while building GoobMusic that belong to other repos. Each says what, where, and what GoobMusic did instead. Nothing here was changed in those repos.

## GoobBar

- **`GoobProbeConsumer` only talks to the test source.** `Tools/Probe/main.swift`, `runConsumer`, uses `GoobRuntime.key("dev.goob.testsource")` and `Trust.peer(... among: ["dev.goob.testsource"])`, so it can't test another source. Instead GoobMusic has its own consumer, `tools/consumer` (Go, on GoobKit's `go/mediasource`), signed as `dev.goob.bar` with the App Group. Reusing `dev.goob.bar` for it works: GoobMusic accepted it while GoobBar's media plugin was connected as `dev.goob.bar` at the same time. A `--source <id>` option on the probe would make it usable for every source.

## GoobKit template

- **Copying the template overwrites the app's own `README.md`** (and would overwrite `CLAUDE.md`). `template/README.md`'s first step copies the whole folder; an app repo that already has its plan in `README.md` loses it. GoobMusic restored its README from git. The step could say to leave those two out (`rsync --exclude README.md --exclude CLAUDE.md`).
- **`wails3 task update:build-assets` leaves the template's names in the MSIX files** (`build/windows/msix/app_manifest.xml`, `template.xml`). GoobMusic fixed them by hand.
- **Leftover template text:** `main.go` has `Description: "GoobKit app template"` and a template comment, and `Panel.svelte`/`panes/Home.svelte` say "GoobKit Template". Easy to miss; a checklist line in the template README would catch it.
- **`System.IsMac()` can be false when `main.js` runs** in a packaged build: the template sets `data-titlebar="inset"` from it before mounting, and in GoobMusic's signed `.app` the attribute was sometimes missing, so the sidebar slid under the traffic lights. GoobMusic also checks the web view's user agent (`/Macintosh/`). The template's `frontend/src/main.js` has the same line.
- **Hardened runtime and native libraries.** An app that links a library from Homebrew (GoobMusic: libmpv) is refused by dyld once it is signed with the team's identity and hardened runtime ("different Team IDs"). GoobMusic copies libmpv and its 49 dependencies into `Contents/Frameworks` and signs them with the same identity (`scripts/bundle_libmpv.py`, `scripts/sign-macos.sh`). The template's README could mention this for any Goob app with native dependencies.
- **Hardened runtime kills JIT.** libmpv runs its built-in Lua scripts with LuaJIT; under the hardened runtime the JIT page is refused and the process is killed (`SIGKILL (Code Signature Invalid)`, "Invalid Page") a moment after start. GoobMusic turns the scripts off (`load-console=no`, `load-stats-overlay=no`, ... in `internal/player/player.go`). Worth a line next to the signing notes.

## Media source contract (`contracts/media-source.md`)

- **"Whether `wails3 tool sign` passes an entitlements file hasn't been checked"**: still not checked. GoobMusic signs with `codesign` directly in `scripts/sign-macos.sh`, after `wails3 package`, the way GoobBar's `build.sh` does.
- **`playItems` reply while the start item is still opening:** the contract says `started` is the index that began; GoobMusic reports it as soon as the item is loaded, and the state right after says `buffering` at the requested position until mpv has opened the stream. That seems to be what the contract means, but it doesn't say what `playback` should be in that moment.

## GoobKit `go/mediasource` (written in this session)

- `Dial` with no allowlist checked the source against nothing and refused every source; found when the first signed consumer connected to signed GoobMusic. Fixed in GoobKit (`fd16b90`): no allowlist means the source's own id.
