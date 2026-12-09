package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/tinwritescode/haumea-studio-go/pkg/desktop"
)

func TestHaumeaDesktopCLIAndWailsWiring(t *testing.T) {
	origExit, origRun, origEmit := exitFunc, runWailsApp, emitEvent
	origDir, origOpen, origSave, origWait := openDirDlg, openFileDlg, saveFileDlg, waitSignal
	t.Cleanup(func() {
		exitFunc, runWailsApp, emitEvent = origExit, origRun, origEmit
		openDirDlg, openFileDlg, saveFileDlg, waitSignal = origDir, origOpen, origSave, origWait
	})
	waitSignal = func() {}
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "")
	t.Setenv("HAUMEA_ENGINE_TOKEN", "")
	t.Setenv("HAUMEA_GAME_DIR", "")
	t.Setenv("HAUMEA_WORKSPACE_DIR", "")
	t.Setenv("HAUMEA_CONFIG_DIR", t.TempDir())

	tmp := t.TempDir()
	inPwn := filepath.Join("..", "..", "tests", "fixtures", "pawn", "maps", "hv_rotation.pwn")
	outPwn := filepath.Join(tmp, "rt.pwn")

	// 1. main() + --pawn-roundtrip + errors.
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	var gotCode int
	exitFunc = func(c int) { gotCode = c }
	os.Args = []string{"haumea-desktop", "--pawn-roundtrip", inPwn, outPwn}
	main()
	if gotCode != 0 {
		t.Fatalf("main roundtrip exited %d", gotCode)
	}
	var errBuf bytes.Buffer
	if run([]string{"--pawn-roundtrip", filepath.Join(tmp, "missing.pwn"), outPwn}, &errBuf) != 1 {
		t.Fatalf("expected read error exit 1")
	}
	if run([]string{"--pawn-roundtrip", inPwn, tmp}, &errBuf) != 1 {
		t.Fatalf("expected write error exit 1")
	}

	// 2. Wails startup wiring (OnStartup, dialogs, EventsEmit, BinaryHandler, IPC server).
	gameDir := filepath.Join(tmp, "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, gameDir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	sockDir, _ := os.MkdirTemp("/tmp", "hmdt*")
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	emitted := ""
	emitEvent = func(_ context.Context, name string, _ ...any) { emitted = name }
	openDirDlg = func(_ context.Context, opts runtime.OpenDialogOptions) (string, error) { return opts.Title, nil }
	openFileDlg = func(_ context.Context, opts runtime.OpenDialogOptions) (string, error) { return opts.Title, nil }
	saveFileDlg = func(_ context.Context, opts runtime.SaveDialogOptions) (string, error) { return opts.DefaultFilename, nil }

	runWailsApp = func(opts *options.App) error {
		opts.OnStartup(context.Background())
		app := opts.Bind[0].(*desktop.App)
		if _, err := app.Dialogs.OpenDirectory("dir"); err != nil {
			return err
		}
		if _, err := app.Dialogs.OpenFile("open", []desktop.FileFilter{{DisplayName: "PWN", Pattern: "*.pwn"}}); err != nil {
			return err
		}
		if _, err := app.Dialogs.SaveFile("save", "x.pwn", []desktop.FileFilter{{DisplayName: "PWN", Pattern: "*.pwn"}}); err != nil {
			return err
		}
		app.State.NotifyChange()
		return nil
	}

	if code := run([]string{"--game", gameDir, "--workspace", tmp, "--open", inPwn, "--agent-socket", sock}, &errBuf); code != 0 {
		t.Fatalf("desktop run failed: %d %s", code, errBuf.String())
	}
	if emitted != "haumea://scene-changed" {
		t.Fatalf("expected haumea://scene-changed event, got %q", emitted)
	}

	// 3. --background mode + Wails error + bad game/open/socket errors.
	if code := run([]string{"--background", "--agent-socket", sock}, &errBuf); code != 0 {
		t.Fatalf("background mode failed: %d", code)
	}
	runWailsApp = func(*options.App) error { return errors.New("wails boom") }
	if code := run([]string{"--agent-socket", sock}, &errBuf); code != 1 {
		t.Fatalf("expected wails error exit 1")
	}
	if code := run([]string{"--game", tmp}, &errBuf); code != 1 {
		t.Fatalf("expected bad game exit 1")
	}
	if code := run([]string{"--open", filepath.Join(tmp, "nope.pwn")}, &errBuf); code != 1 {
		t.Fatalf("expected bad open exit 1")
	}
	blocker := filepath.Join(tmp, "blk")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	if code := run([]string{"--agent-socket", filepath.Join(blocker, "h.sock")}, &errBuf); code != 1 {
		t.Fatalf("expected bad socket exit 1")
	}
	// Exercise default waitSignal cleanly.
	go func() {
		time.Sleep(15 * time.Millisecond)
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	origWait()
}
