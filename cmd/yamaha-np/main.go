// Command yamaha-np controls a Yamaha R-N301 network receiver.
package main

import (
	"os"

	"github.com/sermojohn/yamaha-np-cli/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
