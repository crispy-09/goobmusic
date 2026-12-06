// GoobKit app template: an empty GoobKit window with a sidebar and a settings pane, a tray icon, and on macOS a
// menu bar panel drawn with the same web UI. A new Goob app starts as a copy of this folder; see README.md.
package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Names a new app changes when it copies the template.
const (
	appName     = "GoobMusic"         // window title, tray tooltip and menu
	appID       = "dev.goob.music"    // reverse-DNS; the single-instance key. Match productIdentifier in build/config.yml
	appSettings = "GoobMusic"         // the settings folder's name in the user's config folder
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	startHidden := slices.Contains(os.Args[1:], "--hidden") // used by autostart: start in the tray

	settings, err := NewSettings(appSettings)
	if err != nil {
		log.Fatal(err)
	}

	var mainWindow *application.WebviewWindow
	app := application.New(application.Options{
		Name:        appName,
		Description: "GoobKit app template",
		Services:    []application.Service{application.NewService(settings)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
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
		Width:     880,
		Height:    580,
		MinWidth:  640,
		MinHeight: 420,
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
