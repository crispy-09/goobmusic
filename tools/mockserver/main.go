// Command mockserver runs the mock Subsonic server with its made-up library.
//
//	go run ./tools/mockserver [-addr 127.0.0.1:4533] [-data dir] [-shared] [-rate bytes/s]
//
// -shared makes "Everything Five Times" another user's public playlist (for the "Show playlists shared by others"
// switch).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"goobmusic/internal/mocksubsonic"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:4533", "address to listen on")
	data := flag.String("data", defaultDataDir(), "folder for the generated audio and artwork")
	shared := flag.Bool("shared", false, "make one playlist another user's")
	rate := flag.Int64("rate", 0, "serve stream and download answers at this many bytes a second (0: full speed)")
	flag.Parse()

	start := time.Now()
	srv, err := mocksubsonic.New(*data)
	if err != nil {
		log.Fatalf("mockserver: %v", err)
	}
	srv.SetDownloadRate(*rate)
	if *shared {
		srv.SetPlaylistOwner("pl-4", "someone-else")
	}
	log.Printf("library ready in %s (data in %s)", time.Since(start).Round(time.Millisecond), *data)

	hs := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		hs.Shutdown(shut)
	}()

	fmt.Printf("Mock Subsonic server\n  URL:      http://%s\n  User:     %s\n  Password: %s\n", *addr, mocksubsonic.User, mocksubsonic.Password)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("mockserver: %v", err)
	}
	log.Printf("stopped")
}

func defaultDataDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "goobmusic-mock", "data")
}
