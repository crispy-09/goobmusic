# Third-party software

GoobMusic's own source is under the MIT licence (`LICENSE`). It is built from the direct dependencies below.
Each licence is as declared by the package itself (its licence file in the Go module cache or `node_modules`,
or the `license` field of its `package.json` where it ships no licence file). Versions are the ones pinned in
`go.mod` / `go.sum` and `frontend/package-lock.json`; indirect dependencies are listed there and carry their
own licences.

## Go modules (direct)

| Module | Version | Licence |
| --- | --- | --- |
| github.com/wailsapp/wails/v3 | v3.1.0 | MIT |
| github.com/godbus/dbus/v5 | v5.2.2 | BSD-2-Clause |
| github.com/zalando/go-keyring | v0.2.8 | MIT |
| golang.org/x/sys | v0.48.0 | BSD-3-Clause |
| goobkit/mediasource, goobkit/theme (from `../GoobKit/go`) | local | MIT (GoobKit's `LICENSE`) |

GoobKit's Go modules in turn use golang.org/x/sys (BSD-3-Clause), github.com/godbus/dbus/v5 (BSD-2-Clause) and
github.com/fsnotify/fsnotify (BSD-3-Clause).

## npm packages (frontend, direct)

| Package | Version | Licence | Used |
| --- | --- | --- | --- |
| @goobkit/ui (from `../GoobKit/ui`) | 0.1.0 | MIT | in the app |
| @lucide/svelte | 1.88.0 | ISC (some icons derived from Feather, MIT; see its `LICENSE`) | in the app |
| @wailsio/runtime | 3.1.0 | MIT (declared in `package.json`; no licence file in the package) | in the app |
| svelte | 5.60.2 | MIT | in the app |
| vite | 8.4.1 | MIT | build only |
| @sveltejs/vite-plugin-svelte | 7.3.3 | MIT | build only |

## libmpv and FFmpeg (native libraries)

GoobMusic plays audio through **libmpv**, which uses **FFmpeg**. They are not in this repository: a build links
the copy installed on the system (macOS: Homebrew's `mpv`; Linux: the distribution's libmpv).

- mpv is GPL-2.0-or-later, or LGPL-2.1-or-later when built without its GPL parts; FFmpeg is LGPL-2.1-or-later, or
  GPL when built with `--enable-gpl` (GPL-3.0-or-later with `--enable-version3`). **Homebrew's builds are GPL
  builds**: its FFmpeg is configured with `--enable-gpl --enable-version3`, and some of the libraries it pulls in
  (x264, x265 and others) are GPL themselves.
- On macOS, `scripts/install.sh` and `scripts/sign-macos.sh` copy libmpv and about 50 Homebrew libraries it needs
  into the app (`Contents/Frameworks`, via `scripts/bundle_libmpv.py`). A build you make and use yourself is
  fine. **If you give such an app to anyone else, you are distributing GPL code**: the whole app must then be
  distributed under the GPL (version 3, given Homebrew's FFmpeg), with its complete corresponding source
  (GoobMusic's and GoobKit's, both MIT and so GPL-compatible, plus the bundled libraries' sources) and the
  licence texts. The alternative is to bundle LGPL builds of libmpv and FFmpeg instead. Nothing is distributed
  in binary form by this project.
- On Linux the app links the system's libmpv dynamically and bundles nothing; your distribution's packages carry
  their own licences.

## Other system components

The window is drawn by the system's web view (WKWebView on macOS, WebKitGTK on Linux, WebView2 on Windows), which
is part of the system or installed separately, not bundled.
