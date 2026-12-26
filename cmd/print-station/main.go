// Command print-station serves one simple web page for the 3D printers at home.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/agentic-software-engineers/print-station/internal/cli"
)

// version is the version of this build. A release sets it; a build from the source says dev.
var version = "dev"

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

// execute carries out one call of the command line and returns the exit code: 0 when the command did its work, else 1.
func execute(args []string, out, errOut io.Writer) int {
	// Ctrl-C and SIGTERM end the command in progress.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := cli.New(version)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(errOut)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintf(errOut, "✗ %s\n", err)
		return 1
	}
	return 0
}
