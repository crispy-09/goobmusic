// Command consumer is a test consumer for GoobMusic's media source: it connects the way GoobBar and GoobLink do
// (all trust checks), sends requests and prints what comes back. GoobBar's GoobProbeConsumer only talks to
// GoobKit's test source, hence this one.
//
// On macOS it must be signed as the source is (the Goob team's identity with the App Group, or the same
// certificate of your own without a Team ID, then with no entitlements) as a known consumer:
//
//	go build -o /tmp/consumer ./tools/consumer
//	codesign --force --options runtime --identifier dev.goob.bar --entitlements <goob.entitlements> -s "$ID" /tmp/consumer
//
// Usage: consumer [-source dev.goob.music] [-watch 5s] [-levels] [request.json ...]
// Each argument is one request (a JSON object; "-" reads one per line from stdin). With -watch it subscribes to
// state, queue and lyrics first and prints the pushed events for that long after the requests; -levels adds the
// `levels` topic and prints each message as bars, how long ago its `at` was, and a count a second at the end.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	ms "goobkit/mediasource"
)

func main() {
	source := flag.String("source", "dev.goob.music", "the source's id")
	watch := flag.Duration("watch", 0, "subscribe and print events for this long")
	as := flag.String("as", "dev.goob.bar", "the consumer id sent in hello (must match the signing identifier)")
	levels := flag.Bool("levels", false, "with -watch, also subscribe to levels")
	flag.Parse()

	folder, err := ms.RuntimeFolder()
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	cl, w, err := ms.Dial(ctx, folder, *source, ms.SystemChecker(), nil, ms.ConsumerInfo{ID: *as, Name: "Test consumer"})
	cancel()
	if err != nil {
		fail(err)
	}
	defer cl.Close()
	out := json.NewEncoder(os.Stdout)
	out.Encode(map[string]any{"welcome": w})

	if *watch > 0 {
		topics := []string{"state", "queue", "lyrics"}
		if *levels {
			topics = append(topics, "levels")
		}
		send(cl, out, map[string]any{"type": "subscribe", "topics": topics})
	}
	var reqs []map[string]any
	for _, a := range flag.Args() {
		if a == "-" {
			sc := bufio.NewScanner(os.Stdin)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			for sc.Scan() {
				reqs = append(reqs, parse(sc.Text()))
			}
			continue
		}
		reqs = append(reqs, parse(a))
	}
	for _, r := range reqs {
		send(cl, out, r)
	}
	if *watch > 0 {
		end := time.After(*watch)
		n, began := 0, time.Time{}
		defer func() {
			if *levels && n > 1 {
				out.Encode(map[string]any{"levelsMessages": n, "perSecond": float64(n-1) / time.Since(began).Seconds()})
			}
		}()
		for {
			select {
			case lv := <-cl.Levels():
				if n == 0 {
					began = time.Now()
				}
				n++
				bars, peak := []rune{}, 0
				for i, v := range lv.Bands {
					bars = append(bars, []rune(" ▁▂▃▄▅▆▇█")[int(v*8+0.5)])
					if v > lv.Bands[peak] {
						peak = i
					}
				}
				out.Encode(map[string]any{"type": "levels", "agoMs": time.Now().UnixMilli() - lv.At, "peak": peak, "bars": string(bars)})
			case m := <-cl.Events():
				m["_at"] = time.Now().UnixMilli()
				out.Encode(m)
			case <-cl.Done():
				fmt.Fprintln(os.Stderr, "the source closed the connection")
				return
			case <-end:
				return
			}
		}
	}
}

func parse(s string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		fail(fmt.Errorf("not a JSON object: %s", s))
	}
	return m
}

func send(cl *ms.Client, out *json.Encoder, m map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	r, err := cl.Request(ctx, m)
	if err != nil {
		fail(err)
	}
	r["_ms"] = time.Since(start).Milliseconds()
	out.Encode(r)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "consumer:", err)
	os.Exit(1)
}
