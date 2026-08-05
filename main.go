// Command wsg gives every branch its own folder, backed by one shared git
// history, so several features — or several agents — can run at once without
// stepping on each other.
package main

import (
	"os"

	"github.com/SiddarthAA/wsg/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
