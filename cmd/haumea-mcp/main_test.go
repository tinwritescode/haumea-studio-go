package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestHaumeaMCPCLI(t *testing.T) {
	origExit, origArgs := exitFunc, os.Args
	t.Cleanup(func() { exitFunc, os.Args = origExit, origArgs })
	var gotCode int
	exitFunc = func(c int) { gotCode = c }
	os.Args = []string{"haumea-mcp", "--help"}
	main()
	if gotCode != 0 {
		t.Fatalf("--help exited %d", gotCode)
	}

	var out, errBuf bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	code := run([]string{"--standalone", "--game", "", "--workspace", "", "--socket", "/tmp/x.sock"}, in, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"result"`) {
		t.Fatalf("standalone ping failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if code := run([]string{"--live-only"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("live-only empty stdin failed: %d", code)
	}
	if code := run([]string{"--embedded"}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), failWriter{}, &errBuf); code != 1 {
		t.Fatalf("expected stdio error exit 1, got %d", code)
	}
}
