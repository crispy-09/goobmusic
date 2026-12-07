// GoobMusic: a music library and player for a Subsonic/Navidrome server, and a media source for GoobBar and
// GoobLink. Started from GoobKit's app template: the window with a sidebar and settings, a tray icon, and on macOS a
// menu bar panel drawn with the same web UI. The music itself is in internal/core.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/netpath"
	"goobmusic/internal/offline"
	"goobmusic/internal/scrobble"
	"goobmusic/internal/subsonic"

	"goobkit/theme"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Names a new app changes when it copies the template.
const (
	appName     = "GoobMusic"      // window title, tray tooltip and menu
	appID       = "dev.goob.music" // reverse-DNS; the single-instance key. Match productIdentifier in build/config.yml
	appSettings = "GoobMusic"      // the settings folder's name in the user's config folder
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	startHidden := slices.Contains(os.Args[1:], "--hidden") // used by autostart: start in the tray

	// GOOBMUSIC_INSTANCE=<name> (letters and digits) runs a development copy beside an installed one: its own
	// single-instance key and settings folder ("GoobMusic <name>"), the name in the window title, and never a media
	// source (the installed copy keeps that role).
	title, uniqueID, folder := appName, appID, appSettings
	inst := os.Getenv("GOOBMUSIC_INSTANCE")
	dev := inst != "" && !strings.ContainsFunc(inst, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	if dev {
		title, uniqueID, folder = appName+" ("+inst+")", appID+"."+inst, appSettings+" "+inst
	}

	settings, err := NewSettings(folder)
	if err != nil {
		log.Fatal(err)
	}

	var app *application.App
	// The suite theme (GoobKit's contracts/theme.md): light or dark and the colour, shared by every Goob app. Every
	// change to the shared file, from any app, reaches this app's windows as "goob:theme". GoobMusic never writes
	// artwork colours there: those stay on its own pages (frontend/src/lib/accent.js).
	suiteTheme := theme.NewService(theme.Options{OnChange: func(s theme.State) {
		if app != nil {
			app.Event.Emit("goob:theme", s)
		}
	}})
	defer theme.Shutdown(suiteTheme)
	// Downloads for offline listening (internal/offline), kept in the user's Music folder unless they chose another.
	var musicRef atomic.Pointer[core.Core] // set once the core exists (the core already uses the downloads)
	downloads := offline.New(offline.Options{
		Settings: downloadSettings(settings, folder),
		Client: func() *subsonic.Client {
			if m := musicRef.Load(); m != nil {
				return m.Client()
			}
			return nil
		},
		Online: func() bool { m := musicRef.Load(); return m != nil && m.Online() },
		// a move to another folder failed: the setting goes back to where the downloads still are
		FolderBack: func(folder string) { settings.set("downloadFolder", folder, "go") },
		NetResult: func(err error) {
			if m := musicRef.Load(); m != nil {
				m.NetResult(err)
			}
		},
		OnChange: func(what string) {
			if app != nil {
				app.Event.Emit("music:changed", what)
			}
		},
		Logf: log.Printf,
	})
	// Downloads wait while the network is metered (a hotspot, cellular, Low Data Mode) if the user asked for that
	// (Settings > Downloads); only where the system can tell (macOS).
	var meteredNow atomic.Bool
	stopNet, canTellMetered := netpath.Watch(func(m bool) {
		meteredNow.Store(m)
		downloads.SetMetered(m && settings.Bool("downloadUnmetered", false))
	})
	defer stopNet()
	if settings.Bool("downloadPaused", false) {
		downloads.Pause("", true)
	}
	// a consumer's `show` (GoobBar's Library button): set once the window exists
	var showWindow func(toggle bool)
	// MPRIS on Linux (mpris_linux.go; nothing elsewhere): set once the window exists
	var mprisRef atomic.Pointer[mprisLink]
	// the system's Now Playing on macOS (nowplaying_darwin.go; nothing elsewhere), on the same setting as MPRIS
	var nowPlayingRef atomic.Pointer[nowPlayingLink]
	// the tray's hand-over entries follow the music and the devices offered: set once the tray exists
	var trayRef atomic.Pointer[Tray]
	// Scrobbling to ListenBrainz and Last.fm directly (Settings > Playback > Scrobbling); the logins in the keychain,
	// the listens not yet delivered in the settings folder.
	scrobbler := scrobble.New(scrobble.Options{
		Store:  scrobbleStore(os.Getenv("GOOBMUSIC_KEYCHAIN")),
		Folder: filepath.Dir(settings.path),
		Logf:   log.Printf,
		OnChange: func() {
			if app != nil {
				app.Event.Emit("scrobble:changed")
			}
		},
	})
	scrobbler.SetOn(scrobble.ListenBrainzID, settings.Bool("scrobbleListenBrainz", false))
	scrobbler.SetOn(scrobble.LastfmID, settings.Bool("scrobbleLastfm", false))
	music, err := core.New(core.Options{
		ShowWindow: func(toggle bool) {
			if showWindow != nil {
				showWindow(toggle)
			}
		},
		// GOOBMUSIC_AO picks mpv's audio output for development runs ("null": no sound at all)
		AudioOutput: os.Getenv("GOOBMUSIC_AO"),
		Volume:      settings.Float("volume", 0.8),
		Gapless:     settings.Bool("gapless", true),
		Scrobble:    settings.Bool("scrobble", true),
		Plays:       scrobbler,
		// the queue is kept in the user's settings folder (it holds song titles): never in the repo or the logs
		QueueFile:     filepath.Join(filepath.Dir(settings.path), "queue.json"),
		RememberQueue: settings.Bool("rememberQueue", true),
		// likes made while the server can't be reached, until they are sent (song ids only)
		LikesFile:    filepath.Join(filepath.Dir(settings.path), "likes.json"),
		Keychain:     keychainFor(os.Getenv("GOOBMUSIC_KEYCHAIN"), dev),
		Offline:      downloads,
		DownloadsOff: !settings.Bool("downloads", true),
		LevelsOff:    !settings.Bool("shareLevels", true),
		OnChange: func(what string) {
			if app != nil {
				app.Event.Emit("music:changed", what)
			}
			if m := mprisRef.Load(); m != nil {
				m.Changed(what)
			}
			if n := nowPlayingRef.Load(); n != nil {
				n.Changed(what)
			}
			if what == "connection" {
				scrobbler.Poke() // the network may be back: listens waiting go now
			}
			if t := trayRef.Load(); t != nil && (what == "consumers" || what == "state") {
				t.refreshHandOver()
			}
		},
		Logf: log.Printf,
	})
	if err != nil {
		log.Fatal(err)
	}
	musicRef.Store(music)
	if f := os.Getenv("GOOBMUSIC_SIGNIN_FILE"); f != "" && dev && (os.Getenv("GOOBMUSIC_KEYCHAIN") == "memory" || strings.HasPrefix(os.Getenv("GOOBMUSIC_KEYCHAIN"), "file:")) && !music.Account().SignedIn {
		go devSignIn(music, f)
	}
	if settings.Bool("shareNowPlaying", true) && !dev {
		music.StartSource(core.SourceOptions{}) // a problem is shown in the settings
	}
	settings.OnChange = func(key string, value any) {
		on, _ := value.(bool)
		switch key {
		case "volume":
			if v, ok := value.(float64); ok {
				music.SetVolume(v)
			}
		case "gapless":
			music.SetGapless(on)
		case "rememberQueue":
			music.SetRememberQueue(on)
		case "scrobble":
			music.SetScrobble(on)
		case "scrobbleListenBrainz":
			scrobbler.SetOn(scrobble.ListenBrainzID, on)
		case "scrobbleLastfm":
			scrobbler.SetOn(scrobble.LastfmID, on)
		case "downloads":
			music.SetDownloads(on)
		case "downloadUnmetered":
			downloads.SetMetered(on && meteredNow.Load())
		case "downloadFolder", "downloadFormat", "downloadBitrate", "downloadLimit":
			downloads.Configure(downloadSettings(settings, folder))
		case "shareLevels":
			music.SetLevelsShared(on)
		case "shareNowPlaying":
			if dev {
				return
			}
			if on {
				music.StartSource(core.SourceOptions{})
			} else {
				music.StopSource()
			}
		case "mpris":
			if m := mprisRef.Load(); m != nil {
				m.Set(on)
			}
			if n := nowPlayingRef.Load(); n != nil {
				n.Set(on)
			}
		}
	}

	musicSvc := &Music{c: music, off: downloads, settings: settings, appFolder: folder, canTellMetered: canTellMetered,
		downloadsOn: func() bool { return settings.Bool("downloads", true) },
		// development instances only: a pretend phone for looking at the hand-over buttons (README, Building)
		previewPhone: dev && os.Getenv("GOOBMUSIC_PREVIEW_PHONE") == "1"}
	scrobbling := &Scrobbling{m: scrobbler, openURL: func(u string) error { return app.Browser.OpenURL(u) }}
	var mainWindow *application.WebviewWindow
	app = application.New(application.Options{
		Name:        appName,
		Description: "Music library and player for a Subsonic server",
		Services:    []application.Service{application.NewService(settings), application.NewService(musicSvc), application.NewService(scrobbling), application.NewService(suiteTheme)},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: coverMiddleware(music, downloads),
		},
		// Quitting takes GoobMusic off the Touch Bar and the phone at once (the descriptor and socket go first).
		OnShutdown: func() {
			if m := mprisRef.Load(); m != nil {
				m.Close()
			}
			if n := nowPlayingRef.Load(); n != nil {
				n.Close()
			}
			music.Close()
			scrobbler.Close() // listens not yet delivered stay in their files
			downloads.Close() // a download in progress keeps its part, resumed at the next start
		},
		Mac: application.MacOptions{
			// The app keeps running in the menu bar / tray when its window is closed.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: uniqueID,
			// Opening the app again brings its window forward instead of starting a second copy.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { showMain(mainWindow) },
		},
	})
	settings.app = app

	mainWindow = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     title,
		Width:     int(settings.Float("windowWidth", 1180)),
		Height:    int(settings.Float("windowHeight", 760)),
		MinWidth:  560,
		MinHeight: 480,
		Hidden:    startHidden,
		URL:       "/",
		// Transparent, so the page's own background shows from the first frame (no white flash in dark mode).
		BackgroundType: application.BackgroundTypeTransparent,
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 52,
		},
	})
	devShowPanel = dev && os.Getenv("GOOBMUSIC_SHOW_PANEL") == "1"
	tray := setupTray(app, mainWindow, settings, musicSvc)
	trayRef.Store(tray)
	tray.refreshHandOver()
	showWindow = func(toggle bool) {
		if toggle {
			toggleMain(mainWindow, tray.Visible)
		} else {
			showMain(mainWindow)
		}
	}
	rememberSize(mainWindow, settings)

	// The Dock icon (macOS; General > "Show in the Dock", on by default). Off: the app lives in the menu bar and is
	// in the Dock only while its window is open. Without the menu bar icon the Dock icon stays, or there would be
	// no way back to the app.
	dockIcon = func(windowOpen bool) {
		setDockIcon(windowOpen || settings.Bool("dock", true) || !tray.Visible())
	}
	app.Event.On("settings:changed", func(e *application.CustomEvent) {
		if ch, ok := e.Data.(map[string]any); ok && (ch["key"] == "dock" || ch["key"] == "tray") {
			dockIcon(mainWindow.IsVisible())
		}
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { dockIcon(!startHidden) })
	devName := ""
	if dev {
		devName = inst
	}
	mprisRef.Store(newMPRIS(music, settings, devName, func() { showMain(mainWindow) }, func() { app.Quit() }))
	mprisRef.Load().Set(settings.Bool("mpris", true))
	// "mpris" is the one switch for showing what plays to the system: MPRIS on Linux, Now Playing on macOS
	nowPlayingRef.Store(newNowPlaying(music, dev))
	nowPlayingRef.Load().Set(settings.Bool("mpris", true))

	// Closing the window hides it while the tray icon is shown (the app keeps running there); without the icon,
	// closing the window quits.
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if tray.Visible() {
			mainWindow.Hide()
			dockIcon(false)
		} else {
			app.Quit()
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// rememberSize keeps the window's size in the settings (windowWidth, windowHeight), written a moment after the
// last resize, so the next start opens at the same size.
func rememberSize(w *application.WebviewWindow, settings *Settings) {
	var mu sync.Mutex
	var t *time.Timer
	w.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
		mu.Lock()
		defer mu.Unlock()
		if t != nil {
			t.Stop()
		}
		t = time.AfterFunc(600*time.Millisecond, func() {
			if w.IsMaximised() || w.IsFullscreen() || w.IsMinimised() {
				return
			}
			width, height := w.Size()
			if width > 0 && height > 0 {
				settings.set("windowWidth", float64(width), "go")
				settings.set("windowHeight", float64(height), "go")
			}
		})
	})
}

// dockIcon sets the Dock icon for the main window being open or not (set in main once the tray exists).
var dockIcon = func(windowOpen bool) {}

// showMain brings the main window forward from wherever it is (hidden, minimised, behind other windows).
func showMain(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	dockIcon(true)
	application.InvokeAsync(func() {
		if w.IsMinimised() {
			w.UnMinimise()
		}
		w.Show().Focus()
		if runtime.GOOS == "darwin" {
			application.Get().Show() // also activates the app, so the window comes to the front
		}
	})
}

// toggleMain is `show` with `toggle` (GoobBar's Library button pressed again): a window that is in front (shown,
// not minimised, the key window of the active app) goes away, otherwise it comes to the front as showMain does.
// Going away is hiding the app on macOS (as ⌘H: the Dock icon, the tray and the next `show` bring it back); elsewhere
// the window hides as its close button does while the tray icon is shown, or is minimised without the icon (closing
// would quit).
func toggleMain(w *application.WebviewWindow, trayVisible func() bool) {
	if w == nil {
		return
	}
	application.InvokeAsync(func() {
		if !w.IsVisible() || w.IsMinimised() || !w.IsFocused() {
			showMain(w)
			return
		}
		switch {
		case runtime.GOOS == "darwin":
			application.Get().Hide()
			dockIcon(false)
		case trayVisible():
			w.Hide()
		default:
			w.Minimise()
		}
	})
}

// keychainFor picks where the login is kept. "memory" (for development builds) keeps it only while the app runs:
// an unsigned or ad-hoc signed build changes identity with every build, and the system would ask the user each
// time whether the new build may read the login the previous one saved. "file:<path>" (development instances
// only, for the mock server's login) keeps it in a file, so a restart with the server stopped starts signed in.
func keychainFor(mode string, dev bool) core.Keychain {
	if mode == "memory" {
		return nil
	}
	if p, ok := strings.CutPrefix(mode, "file:"); ok && dev {
		return fileKeychain(p)
	}
	return core.SystemKeychain{}
}

// fileKeychain keeps the login in one file (0600). Development instances only.
type fileKeychain string

func (f fileKeychain) Set(_ string, d []byte) error { return os.WriteFile(string(f), d, 0o600) }
func (f fileKeychain) Get(_ string) ([]byte, error) { return os.ReadFile(string(f)) }
func (f fileKeychain) Delete(_ string) error {
	if err := os.Remove(string(f)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
