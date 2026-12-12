// Command tossr is a self-hosted file storage server. See README.md.
package main

import (
	"os"

	"tossr/internal/server"
)

// version is set at build time: -ldflags "-X main.version=..."
var version = "dev"

func main() {
	os.Exit(server.Main(version, os.Args[1:]))
}
