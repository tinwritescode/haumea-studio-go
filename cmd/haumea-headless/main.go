package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
	"github.com/tinwritescode/haumea-studio-go/pkg/pawn"
)

var (
	exitFunc   = os.Exit
	waitSignal = func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(ch)
		<-ch
	}
)

func main() {
	exitFunc(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	var gameDir, wsDir, openPath, sockPath, rtIn, rtOut string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--game":
			if i+1 < len(args) {
				i++
				gameDir = args[i]
			}
		case "--workspace":
			if i+1 < len(args) {
				i++
				wsDir = args[i]
			}
		case "--open":
			if i+1 < len(args) {
				i++
				openPath = args[i]
			}
		case "--agent-socket":
			if i+1 < len(args) {
				i++
				sockPath = args[i]
			}
		case "--pawn-roundtrip":
			if i+2 < len(args) {
				rtIn, rtOut = args[i+1], args[i+2]
				i += 2
			}
		}
	}

	if rtIn != "" && rtOut != "" {
		src, err := gta.ReadTextLossy(rtIn)
		if err != nil {
			fmt.Fprintf(stderr, "pawn-roundtrip read error: %v\n", err)
			return 1
		}
		doc, _ := pawn.ParseMapFile(rtIn, src)
		if err := os.WriteFile(rtOut, []byte(pawn.ExportPawn(doc)), 0o644); err != nil {
			fmt.Fprintf(stderr, "pawn-roundtrip write error: %v\n", err)
			return 1
		}
		return 0
	}

	state := ipc.NewEngineState()
	if gameDir == "" {
		gameDir = os.Getenv("HAUMEA_GAME_DIR")
	}
	state.WorkspaceDir = wsDir
	if gameDir != "" {
		gm, err := gta.OpenGameMount(gameDir)
		if err != nil {
			fmt.Fprintf(stderr, "failed to mount game %s: %v\n", gameDir, err)
			return 1
		}
		if wsDir != "" {
			gm.MountWorkspaceModels(wsDir)
		}
		state.Game = gm
	}
	if openPath != "" {
		src, err := gta.ReadTextLossy(openPath)
		if err != nil {
			fmt.Fprintf(stderr, "failed to open map %s: %v\n", openPath, err)
			return 1
		}
		doc, _ := pawn.ParseMapFile(openPath, src)
		state.Document = doc
	}

	cfg := ipc.DefaultTransportFromEnv(sockPath)
	srv, err := ipc.StartServer(state, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "failed to start IPC server: %v\n", err)
		return 1
	}
	defer srv.Close()
	waitSignal()
	return 0
}
