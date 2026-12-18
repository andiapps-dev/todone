// Command todone is the ToDone command-line tool: see internal/todonecli.
package main

import (
	"os"

	"todone-web-api/internal/todonecli"
)

func main() {
	os.Exit(todonecli.Run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
