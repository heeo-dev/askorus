package update

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A download that goes wrong on the way (#72): the line goes, goes quiet,
// or the drive fills. Each leaves no part of a program behind and says why.

type dlServer struct {
	src     Source
	prog    []byte
	p       Program
	hits    atomic.Int32
	handler func(w http.ResponseWriter, r *http.Request, prog []byte)
}

func newDLServer(t *testing.T, size int, handler func(w http.ResponseWriter, r *http.Request, prog []byte)) *dlServer {
	d := &dlServer{prog: make([]byte, size), handler: handler}
	rand.Read(d.prog)
	sum := sha256.Sum256(d.prog)
	d.p = Program{OS: "windows", Arch: "amd64", Name: ProgramName("windows", "amd64"), Size: int64(size), SHA256: hex.EncodeToString(sum[:])}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.hits.Add(1)
		if r.URL.Path != "/releases/download/v0.5.1/"+d.p.Name {
			http.NotFound(w, r)
			return
		}
		d.handler(w, r, d.prog)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	d.src = Source{Base: srv.URL + "/releases", Hosts: []string{u.Hostname()}, Agent: "askorus-agent/0.5.0", Transport: srv.Client().Transport}
	return d
}

func (d *dlServer) download(t *testing.T) (string, error) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "askorus-agent.new.exe")
	return dst, d.src.Download(context.Background(), "0.5.1", d.p, dst)
}

func noFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("part of a program was left behind: %v", err)
	}
}

// hijack takes the connection over and writes raw bytes, then closes it:
// the line goes.
func hijack(t *testing.T, w http.ResponseWriter, raw string) {
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	buf.WriteString(raw)
	buf.Flush()
	conn.Close()
}

func TestDownloadCutOff(t *testing.T) {
	for _, c := range []struct {
		name string
		head func(size int) string
	}{
		// GitHub's file host says the length; the line goes halfway.
		{"with a length", func(size int) string { return fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", size) }},
		// A host that does not: the end of the line looks like the end of the file.
		{"without a length", func(int) string { return "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDLServer(t, 64<<10, func(w http.ResponseWriter, r *http.Request, prog []byte) {
				hijack(t, w, c.head(len(prog))+string(prog[:len(prog)/2]))
			})
			dst, err := d.download(t)
			if !errors.Is(err, ErrCut) || errors.Is(err, ErrWrongFile) {
				t.Fatalf("a download cut halfway: %v", err)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("%d of %d bytes", len(d.prog)/2, len(d.prog))) {
				t.Errorf("it does not say how far it came: %v", err)
			}
			noFile(t, dst)
		})
	}
}

// A line that goes quiet is cut off after DownloadIdle, not ten minutes;
// a slow one that keeps sending is not.
func TestDownloadGoesQuiet(t *testing.T) {
	saved := DownloadIdle
	DownloadIdle = 400 * time.Millisecond
	t.Cleanup(func() { DownloadIdle = saved })

	quiet := newDLServer(t, 64<<10, func(w http.ResponseWriter, r *http.Request, prog []byte) {
		w.Header().Set("Content-Length", fmt.Sprint(len(prog)))
		w.Write(prog[:len(prog)/2])
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	})
	start := time.Now()
	dst, err := quiet.download(t)
	if !errors.Is(err, ErrCut) || !strings.Contains(err.Error(), "nothing came") {
		t.Fatalf("a line that went quiet: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("cut off after %v", took)
	}
	noFile(t, dst)

	slow := newDLServer(t, 64<<10, func(w http.ResponseWriter, r *http.Request, prog []byte) {
		w.Header().Set("Content-Length", fmt.Sprint(len(prog)))
		step := len(prog) / 8
		for i := 0; i < len(prog); i += step {
			w.Write(prog[i:min(i+step, len(prog))])
			w.(http.Flusher).Flush()
			time.Sleep(150 * time.Millisecond) // 1.2 s in all, each part well within the idle time
		}
	})
	dst, err = slow.download(t)
	if err != nil {
		t.Fatalf("a slow line that keeps sending: %v", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != string(slow.prog) {
		t.Fatal("the slow download is not the program")
	}
}

// A drive without room for the program and DiskMargin: nothing is fetched.
func TestDownloadNeedsRoom(t *testing.T) {
	saved := freeSpace
	t.Cleanup(func() { freeSpace = saved })
	d := newDLServer(t, 4096, func(w http.ResponseWriter, r *http.Request, prog []byte) { w.Write(prog) })
	freeSpace = func(string) (int64, bool) { return DiskMargin + 4095, true }
	dst, err := d.download(t)
	if !errors.Is(err, ErrDiskFull) || !strings.Contains(err.Error(), "MB needed") {
		t.Fatalf("too little room: %v", err)
	}
	if d.hits.Load() != 0 {
		t.Fatal("it fetched the program without room for it")
	}
	noFile(t, dst)
	freeSpace = func(string) (int64, bool) { return DiskMargin + 4096, true }
	if _, err := d.download(t); err != nil {
		t.Fatalf("just enough room: %v", err)
	}
	// Where the room cannot be read, the download goes ahead.
	freeSpace = func(string) (int64, bool) { return 0, false }
	if _, err := d.download(t); err != nil {
		t.Fatalf("room unknown: %v", err)
	}
}

func TestDiskFreeReadsTheDrive(t *testing.T) {
	free, ok := diskFree(t.TempDir())
	if (runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin") && (!ok || free <= 0) {
		t.Fatalf("diskFree = %d, %v", free, ok)
	}
}

// A drive that is really full (#72). It runs only where
// ASKORUS_TEST_FULL_DIR names a folder on a small drive, for example a
// tmpfs of 1 MB on Linux: making one needs administrator rights, which the
// tests do not have. The room check is turned off so the write itself
// meets the full drive.
func TestDownloadOnAFullDrive(t *testing.T) {
	full := os.Getenv("ASKORUS_TEST_FULL_DIR")
	if full == "" {
		t.Skip("set ASKORUS_TEST_FULL_DIR to a folder on a small drive")
	}
	before, _ := diskFree(full)
	saved := freeSpace
	freeSpace = func(string) (int64, bool) { return 0, false }
	t.Cleanup(func() { freeSpace = saved })
	d := newDLServer(t, int(before)+(4<<20), func(w http.ResponseWriter, r *http.Request, prog []byte) {
		w.Header().Set("Content-Length", fmt.Sprint(len(prog)))
		bw := bufio.NewWriter(w)
		bw.Write(prog)
		bw.Flush()
	})
	dst := filepath.Join(full, "askorus-agent.new.exe")
	err := d.src.Download(context.Background(), "0.5.1", d.p, dst)
	if !errors.Is(err, ErrDiskFull) {
		t.Fatalf("a full drive: %v", err)
	}
	t.Logf("said: %v", err)
	noFile(t, dst)
	if after, _ := diskFree(full); after < before {
		t.Fatalf("the drive had %d bytes free before and %d after", before, after)
	}
	// And the check alone refuses it before fetching anything.
	freeSpace = saved
	d.hits.Store(0)
	err = d.src.Download(context.Background(), "0.5.1", d.p, dst)
	if !errors.Is(err, ErrDiskFull) || d.hits.Load() != 0 {
		t.Fatalf("with the room check: %v (%d requests)", err, d.hits.Load())
	}
	t.Logf("with the room check: %v", err)
}
