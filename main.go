package main

import (
	"os"

	"github.com/nxxhx/telehunting-go/cmd"
)

func main() {
	os.Exit(cmd.Execute(os.Args[1:], os.Stdout, os.Stderr, nil))
}
