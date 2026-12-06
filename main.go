// GoobMusic: a music library and player for a Subsonic/Navidrome server, and a media source for GoobBar and
// GoobLink. Started from GoobKit's app template: the window with a sidebar and settings, a tray icon, and on macOS a
// menu bar panel drawn with the same web UI. The music itself is in internal/core.
package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"slices"

	"goobmusic/internal/core"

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

	settings, err := NewSettings(appSettings)
	if err != nil {
		log.Fatal(err)
	}

	var app *application.App
	music, err := core.New(core.Options{
		// GOOBMUSIC_AO picks mpv's audio output for development runs ("null": no sound at all)
		AudioOutput: os.Getenv("GOOBMUSIC_AO"),
		Volume:      settings.Float("volume", 0.8),
		Gapless:     settings.Bool("gapless", true),
		Scrobble:    settings.Bool("scrobble", true),
		Keychain:    keychainFor(os.Getenv("GOOBMUSIC_KEYCHAIN")),
		OnChange: func(what string) {
			if app != nil {
				app.Event.Emit("music:changed", what)
			}
		},
		Logf: log.Printf,
	})
	if err != nil {
		log.Fatal(err)
	}
	if settings.Bool("shareNowPlaying", true) {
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
		case "scrobble":
			music.SetScrobble(on)
		case "shareNowPlaying":
			if on {
				music.StartSource(core.SourceOptions{})
			} else {
				music.StopSource()
			}
		}
	}

	var mainWindow *application.WebviewWindow
	app = application.New(application.Options{
		Name:        appName,
		Description: "Music library and player for a Subsonic server",
		Services:    []application.Service{application.NewService(settings), application.NewService(&Music{c: music})},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: coverMiddleware(music),
		},
		// Quitting takes GoobMusic off the Touch Bar and the phone at once (the descriptor and socket go first).
		OnShutdown: music.Close,
		Mac: application.MacOptions{
			// The app keeps running in the menu bar / tray when its window is closed.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			// Opening the app again brings its window forward instead of starting a second copy.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { showMain(mainWindow) },
		},
	})
	settings.app = app

	mainWindow = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     appName,
		Width:     1040,
		Height:    680,
		MinWidth:  760,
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
	tray := setupTray(app, mainWindow, settings)

	// Closing the window hides it while the tray icon is shown (the app keeps running there); without the icon,
	// closing the window quits.
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if tray.Visible() {
			mainWindow.Hide()
		} else {
			app.Quit()
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// showMain brings the main window forward from wherever it is (hidden, minimised, behind other windows).
func showMain(w *application.WebviewWindow) {
	if w == nil {
		return
	}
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

// keychainFor picks where the login is kept. "memory" (for development builds) keeps it only while the app runs:
// an unsigned or ad-hoc signed build changes identity with every build, and the system would ask the user each
// time whether the new build may read the login the previous one saved.
func keychainFor(mode string) core.Keychain {
	if mode == "memory" {
		return nil
	}
	return core.SystemKeychain{}
}
