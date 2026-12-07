# Feedback for GoobKit, the contract and GoobBar

Things found while building GoobMusic that belong to other repos. Each says what, where, and what GoobMusic did instead. Nothing here was changed in those repos.

## GoobBar

- **`GoobProbeConsumer` only talks to the test source.** `Tools/Probe/main.swift`, `runConsumer`, uses `GoobRuntime.key("dev.goob.testsource")` and `Trust.peer(... among: ["dev.goob.testsource"])`, so it can't test another source. Instead GoobMusic has its own consumer, `tools/consumer` (Go, on GoobKit's `go/mediasource`), signed as `dev.goob.bar` with the App Group. Reusing `dev.goob.bar` for it works: GoobMusic accepted it while GoobBar's media plugin was connected as `dev.goob.bar` at the same time. A `--source <id>` option on the probe would make it usable for every source.

## GoobKit UI

- **`ProgressBar` has no still "how full" use without a value.** Leaving `value` out draws the moving "working" bar, so a usage line with no limit (GoobMusic's downloads: "2.1 GB used · 85 GB free") can't use it; GoobMusic shows plain text there instead (`views/Downloads.svelte`, `panes/Downloads.svelte`). A `quiet` or `static` option, or a separate meter component, would cover it.

## GoobKit template

- **Copying the template overwrites the app's own `README.md`** (and would overwrite `CLAUDE.md`). `template/README.md`'s first step copies the whole folder; an app repo that already has its plan in `README.md` loses it. GoobMusic restored its README from git. The step could say to leave those two out (`rsync --exclude README.md --exclude CLAUDE.md`).
- **`wails3 task update:build-assets` leaves the template's names in the MSIX files** (`build/windows/msix/app_manifest.xml`, `template.xml`). GoobMusic fixed them by hand.
- **Leftover template text:** `main.go` has `Description: "GoobKit app template"` and a template comment, and `Panel.svelte`/`panes/Home.svelte` say "GoobKit Template". Easy to miss; a checklist line in the template README would catch it.
- **`System.IsMac()` can be false when `main.js` runs** in a packaged build: the template sets `data-titlebar="inset"` from it before mounting, and in GoobMusic's signed `.app` the attribute was sometimes missing, so the sidebar slid under the traffic lights. GoobMusic also checks the web view's user agent (`/Macintosh/`). The template's `frontend/src/main.js` has the same line.
- **Hardened runtime and native libraries.** An app that links a library from Homebrew (GoobMusic: libmpv) is refused by dyld once it is signed with the team's identity and hardened runtime ("different Team IDs"). GoobMusic copies libmpv and its 49 dependencies into `Contents/Frameworks` and signs them with the same identity (`scripts/bundle_libmpv.py`, `scripts/sign-macos.sh`). The template's README could mention this for any Goob app with native dependencies.
- **Hardened runtime kills JIT.** libmpv runs its built-in Lua scripts with LuaJIT; under the hardened runtime the JIT page is refused and the process is killed (`SIGKILL (Code Signature Invalid)`, "Invalid Page") a moment after start. GoobMusic turns the scripts off (`load-console=no`, `load-stats-overlay=no`, ... in `internal/player/player.go`). Worth a line next to the signing notes.
- **`Transport` can't be the main window's bar.** GoobMusic draws its own bottom bar (`frontend/src/components/TransportBar.svelte`) from GoobKit's `IconButton`, `Slider`, `tooltip`, `formatTime` and tokens, and uses `Transport` only in the menu bar panel. For `Transport` to replace that bar it would need:
  - a **horizontal `bar` layout**: artwork and text on the left, the buttons above the seek bar in the middle (capped width, centred), an end slot on the right; in narrow windows the end slot shrinks to its button;
  - **shuffle and repeat** as optional toggles beside previous/next (`shuffle`, `repeat: 'off' | 'all' | 'one'`, `onshuffle`, `onrepeat`, with `can.shuffle` / `can.repeat` following the contract's `shuffle` and `repeat` capabilities), drawn with `pressed` and the repeat-one icon;
  - a **volume slot** (or built-in volume: mute button plus slider, `volume`, `onvolume` called while dragging and on release);
  - a **title area slot** or props: the artwork as a button (`onartwork`, to open Now Playing), the text truncated with a GoobKit tooltip (not `title=`), and a **`status` line** that takes the artist's place (GoobMusic shows "Lost the connection to the server. Press play to try again." there);
  - **unknown length**: with `duration` 0 the remaining time reads `-0:00`; it should show `--:--` (or nothing) and say "Length unknown" as the slider's value text;
  - the play button's `disabled` and labels as today, plus `buffering` (shown as playing, so the button offers Pause).

## Media source contract (`contracts/media-source.md`)

- **"Whether `wails3 tool sign` passes an entitlements file hasn't been checked"**: still not checked. GoobMusic signs with `codesign` directly in `scripts/sign-macos.sh`, after `wails3 package`, the way GoobBar's `build.sh` does.
- **`playItems` timing** (coded to the coordinator's rulings; the contract text is to be updated to match): playback starts as soon as the start item is found; when the request says playing, the time since it arrived is added to the position; the reply comes once the start item has opened (about 14 s at most from the request; `internal` if it can't be played), so the state right after the reply is `playing` or `paused`, not `buffering`. Late finds are placed next to their neighbours from the request and dropped when the queue was replaced. The new player still starts about 40-50 ms behind the old one (the time to open the stream); nothing compensates for that yet.
- **`next` at the end of the queue** answers `ok` and changes nothing (ruling).
- **Trust** (rulings, in `go/mediasource`): `SameUserOnly` exists only with the `goobdev` build tag; check 3 compares with the source's own signing identity; `consumer.id` in `hello` must fit the peer's signing identifier; on macOS a program without an identity neither serves nor connects outside `goobdev`; a release build of GoobMusic drops any custom checker. `hello` must come within 5 s; at most 16 connections. `Dial` without an allowlist accepts the known sources (plus the development ones under `goobdev`). Sub-identifiers (an allowed id with a suffix) are accepted by the code but were not tried with real signed programs.

## GoobKit `go/mediasource` (written in this session)

- `Dial` with no allowlist checked the source against nothing and refused every source; found when the first signed consumer connected to signed GoobMusic. Fixed in GoobKit (`fd16b90`): no allowlist means the source's own id.

## GoobKit components the window redesign had to build (candidates for the kit)

- **VirtualList** (`components/VirtualList.svelte`): fixed-height rows, scrolls with its parent, `scrollToIndex`, load-more at the end; plus the roving keyboard focus that the song list, artist list and queue each reimplement.
- **Shelf** (`components/ShelfSection.svelte` and the sideways rows in `AlbumGrid`): a title, "Show all", scroll arrows.
- **PageHeader**: large cover (or a 2×2 collage, or an icon tile), type label, title, meta line, actions row, an optional tint from the artwork (a helper for the `color-mix` recipe would help).
- **Media tile** (`AlbumTile`): cover with a hover play button, a playing badge and a ⋯ menu. **Skeleton** shapes.
- **Top bar** (`TopBar`): back/forward, search field, trailing actions; `AppWindow` needs a way to inset it beside the traffic lights when the sidebar is narrow.
- **Right panel** (`RightPanel`): a header with a text action (Clear) and close, docked on the frame or floating over the content in narrow windows.
- **`SidebarItem` compact (icon-only) mode** with a tooltip, for narrow windows.
- **`Menu` submenus**, or a picker-dialog pattern such as `AddToPlaylist`.
- **A sortable settings list** (switch per row, drag, Alt+Up/Down, Space toggles), as in Home's settings.
- **`tooltip`** gives a zero-size box on a `display: contents` wrapper; it could warn or fall back to the first child.
- **`Transport`** still lacks the horizontal bar layout listed above; GoobMusic keeps its own transport bar.
- **A framed window** (`components/FrameWindow.svelte`, tokens in `frame.css`): AppWindow's grid with one `--frame` background for top bar, sidebar and a full-width bottom bar, the page in a rounded `--card` with a `--card-border` outline. GoobKit has no frame/card tokens; `--frame: --surface`, `--card: --bg` (light) / `--raised` (dark) and the border mix would belong in `tokens.css`, and AppWindow could take a `framed` variant with a `bottom` slot. The traffic-light inset (`--lights`) is the same thing the Top bar item above asks for.
- **Slider with an always-visible thumb**: the seek and volume sliders show the thumb only on hover in the kit; GoobMusic forces it with a `:global(.gk-slider .thumb)` override (`SeekBar`, `TransportBar`). A `thumb="always"` prop would avoid reaching into the kit's markup.
- **Button and IconButton variants**: a pill primary Button (full radius, larger) and an outlined square IconButton (40 px, 1 px inset outline), done in `PageHeader` with `:global` overrides.
- **Paired arrow group** (‹ › as one outlined pair, with disabled ends) for shelves and paged sections (`ShelfSection`).
- **Sidebar row size**: GoobMusic's rows are 36 px with larger text and a two-line playlist row (cover, name, song count); the kit's `SidebarItem` has no size or subtitle option.
- **A sticky, sortable table header** for virtualised lists (`SongList`): the header sits outside the listbox and shares a `--cols` grid with the rows.
- **WebKit on macOS skips buttons with Tab** unless the system's keyboard navigation is on; keyboard-only paths need lists or fields to land on. Worth a line in GoobKit's README.

## Suite theme adoption

Adopted as the README describes (`theme.NewService`, `followSuiteTheme`, `AppearancePane embedded`, `seedFromImage` + `setLocalSeed` for "Whole app follows the song"). Nothing missing found. One note: an unsigned development build writes the theme to `~/Library/Application Support/Goob/config/` on its first start (the wallpaper's seed), a folder the signed apps don't use; `GOOB_CONFIG_DIR` avoids that when testing.
## Media source: levels

- **`PublishLevels` spacing (GoobKit `go/mediasource`, checked against `a63c3fe`).** The library sends at most one levels message per 1/30 s + 1 ms and, since `a63c3fe`, lets one up to 5 ms early take the next slot. A plain 30 Hz ticker is still 1 ms a tick faster than the slots, so its messages drift into the 5 ms margin and every sixth is refused: measured 25.0 a second (was about 15 before `a63c3fe`). GoobMusic ticks at 1/30 s + 1.2 ms and sends 28.9 a second with none refused. A 30 Hz ticker would get all 30 if the spacing were exactly 1/30 s with the slack (the slot rule already keeps any second from holding more than 30), or if the slack absorbed the accumulated 1 ms a tick.
