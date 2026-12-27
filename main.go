package main

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"

	"flitzdrop/cmd"
	"flitzdrop/internal/ui"
)

func init() {
	runtime.LockOSThread()
}

//go:embed app.ico
var appIcon []byte

func main() {
	if handled, err := ui.RunHelper(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	if len(os.Args) == 1 {
		detachWindowsConsole()
	}
	cmd.SetAppIcon(appIcon)
	if err := cmd.Execute(); err != nil {
		cmd.ReportError(err)
		os.Exit(1)
	}
}
