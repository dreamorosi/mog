package main

import (
	"os"

	"github.com/dreamorosi/mog/internal/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
