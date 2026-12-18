package todonecli

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The tool must know the server only as an outsider does: over HTTP, through the published description. If it imported
// anything of the server's, "it works for the tool" would no longer mean "it works for anyone".
func TestTheToolImportsNothingOfTheServers(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			if strings.Contains(imp.Path.Value, "todone-web-api") {
				t.Errorf("%s imports %s", f, imp.Path.Value)
			}
		}
	}
	if _, err := os.Stat("../../cmd/todone/main.go"); err != nil {
		t.Error(err)
	}
}
