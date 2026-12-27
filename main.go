package main

import (
	_ "embed"
	"os"
	"runtime"

	"flitzdrop/cmd"
)

func init() {
	runtime.LockOSThread()
}

//go:embed app.ico
var appIcon []byte

func main() {
	cmd.SetAppIcon(appIcon)
	if err := cmd.Execute(); err != nil {
		cmd.ReportError(err)
		os.Exit(1)
	}
}
