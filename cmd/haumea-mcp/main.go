package main

import (
	"fmt"
	"io"
	"os"

	"github.com/tinwritescode/haumea-studio-go/pkg/mcp"
)

var exitFunc = os.Exit

func main() {
	exitFunc(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts := mcp.Options{Mode: mcp.AutoLiveOrEmbedded}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			fmt.Fprintln(stdout, "Usage: haumea-mcp [--standalone|--embedded|--live-only] [--game DIR] [--workspace DIR] [--socket PATH]")
			return 0
		case "--standalone", "--embedded":
			opts.Mode = mcp.EmbeddedOnly
		case "--live-only":
			opts.Mode = mcp.LiveIpcOnly
		case "--game":
			if i+1 < len(args) {
				i++
				opts.GameDir = args[i]
			}
		case "--workspace":
			if i+1 < len(args) {
				i++
				opts.WorkspaceDir = args[i]
			}
		case "--socket":
			if i+1 < len(args) {
				i++
				opts.SocketPath = args[i]
			}
		}
	}
	srv := mcp.NewServer(opts)
	if err := srv.RunStdio(stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "mcp stdio error: %v\n", err)
		return 1
	}
	return 0
}
