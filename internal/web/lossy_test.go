// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build lossy

package web

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func envOr(name, or string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return or
}

func envInt(name string, or int) int {
	n, err := strconv.Atoi(envOr(name, strconv.Itoa(or)))
	if err != nil {
		return or
	}
	return n
}

// TestLossyLink is a bench, not a check: the phones' listener sends screen
// copies, for LOSSY_SECONDS, to a client that asks as a phone does over a
// line far and lossy as a phone's on 5G through a VPN. Linux only, no root:
//
//	LOSSY_LOSS=2 go test -tags lossy -run TestLossyLink -v ./internal/web
//
// LOSSY_LOSS (percent), LOSSY_RATE (netem's, 20mbit), LOSSY_WORKERS copies
// at once, or LOSSY_RAMP=1 as many as the phone's rule finds pays;
// LOSSY_BYTES a copy's size; LOSSY_THEN=60:2 the loss made 2% after 60 s,
// the same line grown lossy as the copies go. The line is the loopback of a network namespace
// of its own: 100 ms each way, the VPN's MTU of 1280, the loss each way, the
// machine's own TCP (CUBIC, its defaults).
func TestLossyLink(t *testing.T) {
	if os.Getenv("LOSSY_INSIDE") == "" {
		line := fmt.Sprintf("ip link set lo up mtu 1280 && (ethtool -K lo tso off gso off gro off >/dev/null 2>&1; true) && "+
			"tc qdisc add dev lo root netem delay 100ms loss %s%% rate %s && exec \"$0\" -test.run '^TestLossyLink$'",
			envOr("LOSSY_LOSS", "2"), envOr("LOSSY_RATE", "20mbit"))
		cmd := exec.Command("unshare", "-rn", "sh", "-c", line, os.Args[0])
		cmd.Env = append(os.Environ(), "LOSSY_INSIDE=1")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return
	}
	config(t)
	workers := envInt("LOSSY_WORKERS", 4)
	size := envInt("LOSSY_BYTES", 204_000)
	seconds := envInt("LOSSY_SECONDS", 60)

	start := time.Now()
	dir := t.TempDir()
	files := make([]string, 64)
	for i := range files {
		b := make([]byte, size*(85+i%31)/100)
		rand.Read(b)
		files[i] = filepath.Join(dir, fmt.Sprintf("%02d.webp", i))
		if err := os.WriteFile(files[i], b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	thumb := filepath.Join(dir, "thumb.webp")
	if err := os.WriteFile(thumb, make([]byte, 13_000), 0o644); err != nil {
		t.Fatal(err)
	}
	// The listener as the app opens it, its calls the bench's: the copies
	// sent as a phone's are, from files already made.
	l, err := listenPhones()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/screen/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		sendPicture(w, r, files[n%len(files)], true, nil, false)
	})
	mux.HandleFunc("GET /v1/thumb/{n}", func(w http.ResponseWriter, r *http.Request) {
		sendPicture(w, r, thumb, true, nil, true)
	})
	l.srv.Handler = mux
	// The line changes as the copies go: the namespace is this process's.
	if then, loss, ok := strings.Cut(os.Getenv("LOSSY_THEN"), ":"); ok {
		after, _ := strconv.Atoi(then)
		time.AfterFunc(time.Duration(after)*time.Second, func() {
			out, err := exec.Command("tc", "qdisc", "change", "dev", "lo", "root", "netem", "delay", "100ms", "loss", loss+"%", "rate", envOr("LOSSY_RATE", "20mbit")).CombinedOutput()
			fmt.Printf("%.0fs: loss %s%% %s%v\n", time.Since(start).Seconds(), loss, out, err)
		})
	}
	go l.srv.Serve(l.ln)
	t.Cleanup(func() { l.srv.Close() })
	at := fmt.Sprintf("https://127.0.0.1:%d", l.port)

	// HTTP/1.1 and a pool of kept connections, as the phone's OkHttp:
	// sixteen copies and four who look.
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConnsPerHost: rampMost + 4,
		DisableCompression:  true,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	var next, bytes, copies, failed atomic.Int64
	var mu sync.Mutex
	var took, thumbs []time.Duration
	var wg sync.WaitGroup
	var r *ramp
	if os.Getenv("LOSSY_RAMP") != "" {
		r = newRamp()
		workers = rampMost
		context.AfterFunc(ctx, r.stop)
	}
	for i := range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				if r != nil && !r.lets(i) {
					return
				}
				began := time.Now()
				req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/screen/%d", at, next.Add(1)), nil)
				res, err := client.Do(req)
				if err != nil {
					if ctx.Err() == nil {
						failed.Add(1)
						// As the phone's next address would be: not at once.
						time.Sleep(time.Second)
					}
					continue
				}
				n, err := io.Copy(io.Discard, res.Body)
				res.Body.Close()
				bytes.Add(n)
				if err == nil && res.StatusCode == http.StatusOK {
					copies.Add(1)
					if r != nil {
						r.came(n, time.Since(began))
					}
					mu.Lock()
					took = append(took, time.Since(began))
					mu.Unlock()
				} else if ctx.Err() == nil {
					failed.Add(1)
				}
			}
		})
	}
	// One who looks: a tile every second, while the copies go.
	wg.Go(func() {
		for i := 0; ctx.Err() == nil; i++ {
			time.Sleep(time.Second)
			began := time.Now()
			req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/thumb/%d", at, i), nil)
			if res, err := client.Do(req); err == nil {
				_, err = io.Copy(io.Discard, res.Body)
				res.Body.Close()
				if err == nil {
					thumbs = append(thumbs, time.Since(began))
				}
			}
		}
	})
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	if r != nil {
		fmt.Printf("ramp: %s\n", r.said)
		workers = r.workers
	}
	q := func(of []time.Duration, q float64) time.Duration {
		if len(of) == 0 {
			return 0
		}
		slices.Sort(of)
		return of[int(q*float64(len(of)-1))].Round(10 * time.Millisecond)
	}
	fmt.Printf("loss=%s%% rate=%s workers=%d bytes/s=%.0f copies/s=%.2f copies=%d failed=%d copy p50=%v p90=%v | thumb p50=%v p90=%v\n",
		envOr("LOSSY_LOSS", "2"), envOr("LOSSY_RATE", "20mbit"), workers, float64(bytes.Load())/elapsed, float64(copies.Load())/elapsed, copies.Load(), failed.Load(),
		q(took, 0.5), q(took, 0.9), q(thumbs, 0.5), q(thumbs, 0.9))
}

// ramp is a copy of the phone's rule for how many screen copies it asks at
// once (its Ramp): change them together. A network
// of its own is the one thing the bench has not.
type ramp struct {
	sync.Mutex
	cond    *sync.Cond
	workers int
	over    bool
	skip    int
	speeds  []float64
	before  float64
	once    bool
	settled bool
	said    string
	start   time.Time
}

const rampFirst, rampMost = 4, 16

func newRamp() *ramp {
	r := &ramp{workers: rampFirst, skip: 4 * rampFirst, start: time.Now()}
	r.cond = sync.NewCond(r)
	return r
}

func (r *ramp) lets(i int) bool {
	r.Lock()
	defer r.Unlock()
	for i >= r.workers && !r.over {
		r.cond.Wait()
	}
	return !r.over
}

func (r *ramp) stop() {
	r.Lock()
	r.over = true
	r.Unlock()
	r.cond.Broadcast()
}

func (r *ramp) came(n int64, took time.Duration) {
	r.Lock()
	defer r.Unlock()
	defer r.cond.Broadcast()
	if r.over {
		return
	}
	if r.skip > 0 {
		r.skip--
		return
	}
	r.speeds = append(r.speeds, float64(n)/took.Seconds())
	if len(r.speeds) < 4*r.workers {
		return
	}
	slices.Sort(r.speeds)
	speed := r.speeds[len(r.speeds)/2]
	r.speeds = nil
	r.said += fmt.Sprintf("%.0fs %d→%.0fB/s each; ", time.Since(r.start).Seconds(), r.workers, speed)
	switch {
	case r.settled && r.before == 0:
		r.before = speed
	case r.settled:
		switch {
		case speed >= r.before*5/8 && (r.workers >= rampMost || speed <= r.before*8/5):
			r.once = false
		case r.once:
			r.settled, r.once, r.before, r.skip, r.workers = false, false, 0, 4*rampFirst, rampFirst
			r.said += "again; "
		default:
			r.once = true
		}
	case r.before > 0 && speed < r.before*5/8:
		r.settle(r.workers/2, 0)
	case r.before > 0 && !r.once:
		r.once = true
	case r.workers >= rampMost:
		r.settle(r.workers, speed)
	default:
		r.before, r.once, r.skip, r.workers = speed, false, 4*r.workers, 2*r.workers
	}
}

func (r *ramp) settle(n int, speed float64) {
	r.settled, r.once, r.before = true, false, speed
	if n != r.workers {
		r.skip, r.workers, r.before = r.workers, n, 0
	}
}
