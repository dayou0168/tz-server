package main

import (
	"fmt"
	"os"
	"runtime/debug"
)

var (
	version   = "1.0.2"
	gitCommit = ""
	buildTime = ""
)

func printVersionIfRequested(name string) bool {
	if len(os.Args) != 2 || (os.Args[1] != "--version" && os.Args[1] != "version") {
		return false
	}
	goVersion := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		goVersion = info.GoVersion
		if gitCommit == "" {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					gitCommit = setting.Value
					break
				}
			}
		}
	}
	fmt.Printf("%s %s (commit %s, built %s, %s)\n",
		name, valueOrUnknown(version), valueOrUnknown(gitCommit), valueOrUnknown(buildTime), goVersion)
	return true
}

func valueOrUnknown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}
