package main

import (
	"bufio"
	"context"
	"os"
	"strings"
	"time"

	"goobmusic/internal/core"
)

// devSignIn signs a development instance in from a file of NV_URL=, NV_USER= and NV_PASS= lines
// (GOOBMUSIC_SIGNIN_FILE), so it can be tried against a server without typing the password into its window. Only
// for development runs that keep the login in memory (GOOBMUSIC_KEYCHAIN=memory: nothing is stored) or, for the mock
// server, in a file (GOOBMUSIC_KEYCHAIN=file:<path>). Nothing from the file is logged.
func devSignIn(music *core.Core, path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	v := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, val, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok {
			v[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(val), `"'`)
		}
	}
	for try := 0; try < 10; try++ { // the server may still be starting
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := music.SignIn(ctx, v["NV_URL"], v["NV_USER"], v["NV_PASS"])
		cancel()
		if err == nil {
			if os.Getenv("GOOBMUSIC_PLAY_AT_START") == "1" {
				playRestored(music)
			}
			return
		}
		time.Sleep(2 * time.Second)
	}
	println("development sign-in failed") // never the error: it could name the server
}

// playRestored plays the queue restored at sign-in (GOOBMUSIC_PLAY_AT_START=1 with GOOBMUSIC_SIGNIN_FILE), so a
// test run can start music without a click: e.g. to check the system's Now Playing from the command line.
func playRestored(music *core.Core) {
	for try := 0; try < 50; try++ {
		if music.NowPlaying().Song != nil {
			music.Play()
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
