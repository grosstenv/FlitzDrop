package main

import (
	_ "embed"
	"fmt"
	"os"

	"flitzdrop/cmd"
)

//go:embed app.ico
var appIcon []byte

func main() {
	cmd.SetAppIcon(appIcon)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
