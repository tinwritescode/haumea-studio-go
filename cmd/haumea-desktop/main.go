package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	desktopassets "github.com/tinwritescode/haumea-studio-go/apps/desktop"
	"github.com/tinwritescode/haumea-studio-go/pkg/desktop"
	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
	"github.com/tinwritescode/haumea-studio-go/pkg/pawn"
)

var (
	exitFunc     = os.Exit
	runWailsApp  = wails.Run
	emitEvent    = runtime.EventsEmit
	openDirDlg   = runtime.OpenDirectoryDialog
	openFileDlg  = runtime.OpenFileDialog
	saveFileDlg  = runtime.SaveFileDialog
	waitSignal   = func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(ch)
		<-ch
	}
)

type wailsDialogProvider struct {
	ctx context.Context
}

func toWailsFilters(filters []desktop.FileFilter) []runtime.FileFilter {
	out := make([]runtime.FileFilter, len(filters))
	for i, f := range filters {
		out[i] = runtime.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern}
	}
	return out
}

func (d *wailsDialogProvider) OpenDirectory(title string) (string, error) {
	return openDirDlg(d.ctx, runtime.OpenDialogOptions{Title: title})
}

func (d *wailsDialogProvider) OpenFile(title string, filters []desktop.FileFilter) (string, error) {
	return openFileDlg(d.ctx, runtime.OpenDialogOptions{Title: title, Filters: toWailsFilters(filters)})
}

func (d *wailsDialogProvider) SaveFile(title, defaultFilename string, filters []desktop.FileFilter) (string, error) {
	return saveFileDlg(d.ctx, runtime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: defaultFilename,
		Filters:         toWailsFilters(filters),
	})
}

func main() {
	exitFunc(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	var gameDir, wsDir, openPath, sockPath, rtIn, rtOut string
	background := false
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
		case "--background", "--headless":
			background = true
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

	wsCfg := ipc.LoadWorkspaceConfig()
	if gameDir == "" {
		gameDir = os.Getenv("HAUMEA_GAME_DIR")
	}
	if gameDir == "" {
		gameDir = wsCfg.GameDir
	}
	if wsDir == "" {
		wsDir = os.Getenv("HAUMEA_WORKSPACE_DIR")
	}
	if wsDir == "" {
		wsDir = wsCfg.WorkspaceDir
	}

	state := ipc.NewEngineState()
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

	ipcCfg := ipc.DefaultTransportFromEnv(sockPath)
	ipcSrv, err := ipc.StartServer(state, ipcCfg)
	if err != nil {
		fmt.Fprintf(stderr, "failed to start IPC server: %v\n", err)
		return 1
	}
	defer ipcSrv.Close()

	if background {
		waitSignal()
		return 0
	}

	app := desktop.NewApp(state, nil)
	err = runWailsApp(&options.App{
		Title:  "Haumea Studio Go",
		Width:  1440,
		Height: 900,
		AssetServer: &assetserver.Options{
			Assets:  desktopassets.Assets(),
			Handler: app.BinaryHandler(),
		},
		OnStartup: func(ctx context.Context) {
			app.Dialogs = &wailsDialogProvider{ctx: ctx}
			state.Mu.Lock()
			state.OnChange = func() { emitEvent(ctx, "haumea://scene-changed") }
			state.Mu.Unlock()
		},
		Bind: []any{app},
	})
	if err != nil {
		fmt.Fprintf(stderr, "wails desktop error: %v\n", err)
		return 1
	}
	return 0
}
