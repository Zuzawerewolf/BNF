package demo

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func bz2(t *testing.T, data []byte) []byte {
	t.Helper()
	if _, err := exec.LookPath("bzip2"); err != nil {
		t.Skip("sem bzip2 na máquina")
	}
	cmd := exec.Command("bzip2", "-c")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func anyHost(string) bool { return true }

func TestFetchWaitsFor404(t *testing.T) {
	raw := bytes.Repeat([]byte("PBDEMS2\x00"), 1000)
	packed := bz2(t, raw)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			http.NotFound(w, r)
			return
		}
		w.Write(packed)
	}))
	defer srv.Close()
	d := &Downloader{AllowHost: anyHost, Wait: 5 * time.Second, Every: 10 * time.Millisecond}
	dst := filepath.Join(t.TempDir(), "x", "m.dem")
	if err := d.Fetch(context.Background(), srv.URL+"/730/m.dem.bz2", dst); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if !bytes.Equal(got, raw) || hits.Load() != 3 {
		t.Fatalf("len %d hits %d", len(got), hits.Load())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), ".baixando-*"))
	if len(left) != 0 {
		t.Fatalf("sobrou temporário: %v", left)
	}
}

func TestFetchGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	d := &Downloader{AllowHost: anyHost, Wait: 50 * time.Millisecond, Every: 10 * time.Millisecond}
	err := d.Fetch(context.Background(), srv.URL+"/m.dem.bz2", filepath.Join(t.TempDir(), "m.dem"))
	if !errors.Is(err, ErrGone) {
		t.Fatalf("veio %v", err)
	}
}

func TestFetchLimits(t *testing.T) {
	raw := bytes.Repeat([]byte("a"), 10000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	defer srv.Close()
	d := &Downloader{AllowHost: anyHost, MaxBytes: 5000}
	err := d.Fetch(context.Background(), srv.URL+"/m.dem", filepath.Join(t.TempDir(), "m.dem"))
	if !errors.Is(err, ErrTooBig) {
		t.Fatalf("veio %v", err)
	}
	if err := (&Downloader{}).Fetch(context.Background(), srv.URL+"/m.dem", "x"); !errors.Is(err, ErrHost) {
		t.Fatalf("host local passou: %v", err)
	}
	for host, ok := range map[string]bool{"replay183.valve.net": true, "evil.net": false, "valve.net.evil.com": false} {
		if ValveHost(host) != ok {
			t.Errorf("%s: %v", host, !ok)
		}
	}
}
