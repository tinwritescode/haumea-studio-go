package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestHaumeaHeadlessCLI(t *testing.T) {
	origExit, origWait := exitFunc, waitSignal
	t.Cleanup(func() { exitFunc, waitSignal = origExit, origWait })
	waitSignal = func() {}
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "")
	t.Setenv("HAUMEA_ENGINE_TOKEN", "")
	t.Setenv("HAUMEA_GAME_DIR", "")

	tmp := t.TempDir()
	// 1. Golden Pawn roundtrip via --pawn-roundtrip + main().
	inPwn := filepath.Join("..", "..", "tests", "fixtures", "pawn", "maps", "hv_rotation.pwn")
	_ = os.MkdirAll(filepath.Join(tmp, "v1"), 0o700)
	_ = os.MkdirAll(filepath.Join(tmp, "v2"), 0o700)
	rt1 := filepath.Join(tmp, "v1", "hv_rotation.pwn")
	rt2 := filepath.Join(tmp, "v2", "hv_rotation.pwn")
	var gotCode int
	exitFunc = func(c int) { gotCode = c }
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"haumea-headless", "--pawn-roundtrip", inPwn, rt1}
	main()
	if gotCode != 0 {
		t.Fatalf("main roundtrip exited %d", gotCode)
	}
	var errBuf bytes.Buffer
	if code := run([]string{"--pawn-roundtrip", rt1, rt2}, &errBuf); code != 0 {
		t.Fatalf("roundtrip2 exited %d: %s", code, errBuf.String())
	}
	b1, _ := os.ReadFile(rt1)
	b2, _ := os.ReadFile(rt2)
	if !bytes.Equal(b1, b2) {
		t.Fatalf("roundtrip not byte-identical")
	}
	// Roundtrip read & write error paths.
	if code := run([]string{"--pawn-roundtrip", filepath.Join(tmp, "nope.pwn"), rt1}, &errBuf); code != 1 {
		t.Fatalf("expected read error exit 1")
	}
	if code := run([]string{"--pawn-roundtrip", inPwn, tmp}, &errBuf); code != 1 {
		t.Fatalf("expected write error exit 1")
	}

	// 2. Full headless startup with synthetic game + workspace + --open + --agent-socket.
	gameDir := filepath.Join(tmp, "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, gameDir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	sockDir, _ := os.MkdirTemp("/tmp", "hmhd*")
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "h.sock")
	if code := run([]string{"--game", gameDir, "--workspace", tmp, "--open", inPwn, "--agent-socket", sock}, &errBuf); code != 0 {
		t.Fatalf("headless run failed: %d %s", code, errBuf.String())
	}
	// Env fallback + errors: bad game dir, missing open map, invalid socket dir.
	t.Setenv("HAUMEA_GAME_DIR", tmp)
	if code := run(nil, &errBuf); code != 1 {
		t.Fatalf("expected bad game dir exit 1")
	}
	t.Setenv("HAUMEA_GAME_DIR", "")
	if code := run([]string{"--open", filepath.Join(tmp, "nope.pwn")}, &errBuf); code != 1 {
		t.Fatalf("expected bad open map exit 1")
	}
	blocker := filepath.Join(tmp, "blk")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	if code := run([]string{"--agent-socket", filepath.Join(blocker, "h.sock")}, &errBuf); code != 1 {
		t.Fatalf("expected bad socket exit 1")
	}
	// Exercise default waitSignal cleanly with SIGTERM.
	go func() {
		time.Sleep(15 * time.Millisecond)
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	origWait()
}
