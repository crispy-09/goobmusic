package main

import (
	_ "embed"
	"log"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Tray icons: a template image on macOS (drawn black, the menu bar tints it), a coloured one elsewhere.
//
//go:embed build/tray/tray-template.png
var trayTemplateIcon []byte

//go:embed build/tray/tray.png
var trayIcon []byte

const (
	panelWidth  = 340
	panelHeight = 420
)

// Tray is the menu bar / tray icon. On macOS a click opens the menu bar panel (a web view in an NSPanel) and a
// right-click opens the menu; on Windows and Linux a click shows the main window and the menu has the rest.
type Tray struct {
	music      *Music
	toPhone    *application.MenuItem // "Play on the phone"
	fromPhone  *application.MenuItem // "Play here what the phone plays"
	app        *application.App
	tray       *application.SystemTray
	panel      *application.WebviewWindow // macOS only
	mainWindow *application.WebviewWindow
	visible    bool
}

// devShowPanel is set by main for a development instance started with GOOBMUSIC_SHOW_PANEL=1.
var devShowPanel bool

func setupTray(app *application.App, mainWindow *application.WebviewWindow, settings *Settings, music *Music) *Tray {
	t := &Tray{app: app, mainWindow: mainWindow, music: music}
	t.tray = app.SystemTray.New()
	t.tray.SetTooltip(appName)

	menu := app.NewMenu()
	menu.Add("Open " + appName).OnClick(func(*application.Context) { showMain(mainWindow) })
	// Hand-over with the phone, through GoobLink (shown only while it offers a linked phone; see handOver)
	t.toPhone = menu.Add("Play on the phone").OnClick(func(*application.Context) { t.move("device") }).SetHidden(true)
	t.fromPhone = menu.Add("Play here what the phone plays").OnClick(func(*application.Context) { t.move("source") }).SetHidden(true)
	menu.AddSeparator()
	menu.Add("Quit " + appName).OnClick(func(*application.Context) { app.Quit() })
	t.tray.SetMenu(menu)

	if runtime.GOOS == "darwin" {
		t.tray.SetTemplateIcon(trayTemplateIcon)
		t.panel = newPanel(app)
		t.tray.AttachWindow(t.panel).WindowOffset(4)
		t.tray.OnRightClick(func() { t.tray.OpenMenu() })
	} else {
		t.tray.SetIcon(trayIcon)
		t.tray.OnClick(func() { showMain(mainWindow) })
	}
	if runtime.GOOS == "linux" {
		// The item's id and title (Wails would call it "Wails"); trays list and remember items by them. Not on
		// macOS, where a label is drawn beside the icon.
		t.tray.SetLabel(appName)
	}

	// The panel asks for the main window (optionally at a pane) with this event.
	app.Event.On("panel:open-main", func(e *application.CustomEvent) {
		if t.panel != nil {
			t.panel.Hide()
		}
		showMain(mainWindow)
		if pane, ok := e.Data.(string); ok && pane != "" {
			mainWindow.EmitEvent("navigate", pane)
		}
	})
	app.Event.On("app:quit", func(*application.CustomEvent) { app.Quit() })

	// GOOBMUSIC_SHOW_PANEL=1 (development instances only): show the panel shortly after start, for screenshots
	// without clicking the icon.
	if devShowPanel && t.panel != nil {
		go func() {
			time.Sleep(2500 * time.Millisecond)
			application.InvokeAsync(func() { t.panel.SetPosition(900, 40); t.panel.Show() })
		}()
	}

	// The "Show in menu bar" switch (key "tray", on by default).
	t.setVisible(settings.Bool("tray", true))
	app.Event.On("settings:changed", func(e *application.CustomEvent) {
		if ch, ok := e.Data.(map[string]any); ok && ch["key"] == "tray" {
			on, _ := ch["value"].(bool)
			t.setVisible(on)
		} else if ok && ch["key"] == "phoneButtons" {
			t.refreshHandOver()
		}
	})
	return t
}

// move asks GoobLink to move the music (to: "device" or "source").
func (t *Tray) move(to string) {
	if d, _, _ := t.music.handOver(); d != nil {
		if err := t.music.MoveMusic(d.Via, d.ID, to); err != nil {
			log.Printf("hand-over: %v", err)
		}
	}
}

// refreshHandOver shows the hand-over entries that make sense now.
func (t *Tray) refreshHandOver() {
	_, to, from := t.music.handOver()
	application.InvokeAsync(func() {
		t.toPhone.SetHidden(!to)
		t.fromPhone.SetHidden(!from)
	})
}

func (t *Tray) setVisible(on bool) {
	t.visible = on
	application.InvokeAsync(func() {
		if on {
			t.tray.Show()
		} else {
			if t.panel != nil {
				t.panel.Hide()
			}
			t.tray.Hide()
		}
	})
}

// Visible reports whether the icon is shown. Closing the main window keeps the app running only when it is: with no
// icon there would be no way back to the app. On Linux that also needs a tray on the desktop to show it.
func (t *Tray) Visible() bool { return t.visible && trayHostPresent() }

// newPanel creates the menu bar panel once, hidden, so its page is already loaded when the icon is clicked: showing
// it is then only a window move and an order-front, with no page load in between.
func newPanel(app *application.App) *application.WebviewWindow {
	panel := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:            "panel",
		Width:           panelWidth,
		Height:          panelHeight,
		URL:             "/#panel",
		Frameless:       true,
		Hidden:          true,
		DisableResize:   true,
		AlwaysOnTop:     true,
		HideOnFocusLost: true, // click-away closes it
		// Escape is handled by the page (lib/layers.js): it closes an open menu first and hides the panel only when
		// nothing else is open. Wails' HideOnEscape would hide the panel before the page saw the key.
		BackgroundType: application.BackgroundTypeTransparent,
		Mac: application.MacWindow{
			// An NSPanel that doesn't activate the app: it takes keyboard focus without pulling the main window
			// (or the Dock icon) forward, the way the system's own menu bar extras behave.
			WindowClass:      application.MacWindowClassPanel,
			PanelPreferences: application.MacPanelPreferences{NonActivating: true},
			WindowLevel:      application.MacWindowLevelPopUpMenu,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorTransient |
				application.MacWindowCollectionBehaviorIgnoresCycle,
			CornerRadius: 12,
		},
	})
	// Tell the page each time it is shown, so it can put focus in its first field.
	panel.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		panel.EmitEvent("panel:shown")
	})
	return panel
}
