package main

import (
	"fmt"
	"os"
	"runtime/debug"
)

var (
	version      = "1.0.2"
	gitCommit    = ""
	gitBranch    = ""
	gitTreeState = ""
	buildTime    = ""
)

type buildMetadata struct {
	Version   string
	Commit    string
	Branch    string
	TreeState string
	BuildTime string
	GoVersion string
}

func currentBuildMetadata() buildMetadata {
	meta := buildMetadata{
		Version:   valueOrUnknown(version),
		Commit:    valueOrUnknown(gitCommit),
		Branch:    valueOrUnknown(gitBranch),
		TreeState: valueOrUnknown(gitTreeState),
		BuildTime: valueOrUnknown(buildTime),
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		meta.GoVersion = info.GoVersion
		settings := map[string]string{}
		for _, setting := range info.Settings {
			settings[setting.Key] = setting.Value
		}
		if meta.Commit == "unknown" {
			meta.Commit = valueOrUnknown(settings["vcs.revision"])
		}
		if meta.TreeState == "unknown" {
			switch settings["vcs.modified"] {
			case "true":
				meta.TreeState = "dirty"
			case "false":
				meta.TreeState = "clean"
			}
		}
	}
	meta.GoVersion = valueOrUnknown(meta.GoVersion)
	return meta
}

func printVersionIfRequested(name string) bool {
	if len(os.Args) != 2 || (os.Args[1] != "--version" && os.Args[1] != "version") {
		return false
	}
	meta := currentBuildMetadata()
	fmt.Printf("%s %s (commit %s, built %s, %s)\n", name, meta.Version, meta.Commit, meta.BuildTime, meta.GoVersion)
	return true
}

func valueOrUnknown(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}
