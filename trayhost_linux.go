//go:build linux

package main

import "github.com/godbus/dbus/v5"

// trayHostPresent reports whether something on the desktop shows tray icons: a StatusNotifierWatcher on the session
// bus (a panel's tray, KDE Plasma, GNOME's AppIndicator extension). Without one the icon is never seen, so closing
// the window must not leave the app running out of reach.
func trayHostPresent() bool {
	conn, err := dbus.SessionBus() // shared connection (Wails' tray uses it too), not closed
	if err != nil {
		return false
	}
	var has bool
	if conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has) != nil {
		return false
	}
	return has
}
