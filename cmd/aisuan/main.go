package main

import (
	"os"

	"aisuan/internal/cli"
	"aisuan/internal/tui"
)

func main() {
	root := cli.NewRootCmd(os.Stdout, os.Stdin)
	root.AddCommand(tui.Command())
	os.Exit(cli.RunCommand(root, os.Args[1:], os.Stdout))
}
