// Command desktop is the native Intunja desktop application.
package main

import (
	"log"

	"github.com/mindsgn-studio/intunja/internal/desktop"
)

// version is replaced by MyGo's build metadata in packaged builds; it is a
// fallback for development builds.
var version = "dev"

func main() {
	if err := desktop.Run(version); err != nil {
		log.Fatal(err)
	}
}
