// Package macos is the macOS Centre for package nowplaying: MPNowPlayingInfoCenter for what is playing and
// MPRemoteCommandCenter for the commands (MediaPlayer.framework, through cgo). Every MediaPlayer call runs on the
// main queue; the command handlers answer at once and the player is driven off the main thread. Darwin only; on
// other systems the package is empty.
package macos
