// genvectors writes the Go-generated conformance vectors the TypeScript
// client is tested against:
//
//	go run ./cmd/genvectors > web/testdata/vectors.json
package main

import (
	"fmt"
	"os"

	"todone-web-api/internal/vectors"
)

func main() {
	b, err := vectors.Generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Stdout.Write(b)
	os.Stdout.Write([]byte("\n"))
}
