# Security

## Reporting a problem

Please report security problems privately, through GitHub's private vulnerability reporting: on
https://github.com/crispy-09/goobmusic, open the **Security** tab and choose **Report a vulnerability**. Don't open
a public issue for them. GoobMusic is one person's hobby project: reports are read, but there is no promised
response time.

## Scope

In scope: this repository's code and build scripts, which includes

- the Subsonic login (kept in the system keychain as a salted token, never the password) and anything that could
  leak it: URLs carrying the token are never meant to reach logs, error text or the window;
- the scrobbling logins (ListenBrainz token, Last.fm secret and session key), which go from the window to Go once
  and live in the keychain;
- what the window (web view) can make Go do: the settings it may change are a fixed, checked list; covers are
  served through the app's own `/cover/<id>` route as raster images only;
- downloads: the app must never delete, move or overwrite files it can't prove it made, nor follow links out of
  its folders;
- the media source (the local socket GoobBar and GoobLink connect to) and its trust checks.

Out of scope: problems in your Subsonic/Navidrome server, in libmpv/ffmpeg, Wails, WebKit/WebView2 or other
dependencies (report those upstream), and in GoobKit (report at https://github.com/crispy-09/goobkit).

## Trust model

GoobMusic trusts the music server you sign in to with the files and data it sends, but checks what it keeps:
downloads must look like audio of the expected kind and size before they are kept. On macOS the media source
accepts only programs signed by the same Apple team (or, for a build signed with a certificate of your own that has
no Team ID, with that same certificate), with an allowed identifier; an ad hoc signed build trusts nobody and
doesn't serve. **On Linux (and Windows), any program running as the same user can control playback
and read what is playing** through the media source's socket and, on Linux, MPRIS: there is no code signature to
check there. A server given as `http://` sends the login token unencrypted; the app marks such servers.
