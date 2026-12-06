// Command signin stores a server login in the keychain the way GoobMusic's sign-in does, for testing a signed build
// without clicking through its window (the mock server's login, never a real one in scripts).
//
// The keychain lets an item be read without asking by programs matching its creator's signature, so on macOS sign
// this tool like the app (identifier dev.goob.music, the same identity); otherwise the app asks to read it.
//
//	signin -server http://127.0.0.1:4533 -user test < password-file
//	signin -forget
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"goobmusic/internal/keychain"
	"goobmusic/internal/subsonic"
)

const account = "server-login" // as internal/core

func main() {
	server := flag.String("server", "", "server URL")
	user := flag.String("user", "", "user name")
	forget := flag.Bool("forget", false, "remove the stored login")
	flag.Parse()
	if *forget {
		if err := keychain.Delete(account); err != nil && err != keychain.ErrNotFound {
			fail(err)
		}
		return
	}
	pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pw = strings.TrimRight(pw, "\r\n")
	a, err := subsonic.NewAuth(*server, *user, pw)
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := subsonic.New(a).Ping(ctx); err != nil {
		fail(err)
	}
	data, _ := json.Marshal(a)
	if err := keychain.Set(account, data); err != nil {
		fail(err)
	}
	fmt.Println("stored")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "signin:", err)
	os.Exit(1)
}
