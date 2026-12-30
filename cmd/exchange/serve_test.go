//go:build unix

package main

import (
	"bufio"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The server must close its journal properly when it is stopped with Ctrl+C,
// even while a browser has a stream open.
func TestServeUntilInterrupted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.jsonl.gz")
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- serve([]string{"--addr", "127.0.0.1:0", "--journal", path}, w)
		w.Close()
	}()
	out := bufio.NewReader(r)
	line, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(io.Discard, out)
	_, url, _ := strings.Cut(strings.TrimSpace(line), " at ")
	res, err := http.Get(url + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if text, err := call(t, "replay", path); err != nil || !strings.Contains(text, "matches the recorded session exactly") {
		t.Fatalf("%v\n%s", err, text)
	}
}
