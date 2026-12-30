package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/mindsgn-studio/intunja/core/cmd"
)

// version is set at build time with: -ldflags "-X main.version=v1.2.3".
var version = "v0.0.0-dev"

func main() {
	configPath := flag.String("config", "", "Path to configuration file (default: per-user config directory)")
	showVersion := flag.Bool("version", false, "Show version information")

	flag.Parse()

	if *showVersion {
		fmt.Printf("Intunja %s\n", version)
		os.Exit(0)
	}

	if err := cmd.Run(*configPath, version); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
