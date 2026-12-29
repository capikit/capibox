// Command capibox is one self-contained program: the server that keeps
// containers running, with its REST API and its panel, and the commands that
// use a server from anywhere.
package main

import (
	"os"

	"github.com/capikit/capibox/internal/cli"
	"github.com/capikit/capibox/internal/container"
)

func main() {
	// The same binary is PID 1 of every container the built-in engine runs.
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
