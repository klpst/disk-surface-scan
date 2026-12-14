package main

import (
	"os"

	"github.com/klpst/disk-surface-scan/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.Stdio{}))
}
