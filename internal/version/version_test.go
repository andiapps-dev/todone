package version

import (
	"os"
	"regexp"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every place that shows a version must show this one.
func TestEverythingAgreesOnTheVersion(t *testing.T) {
	cases := []struct{ file, pattern string }{
		{"../../web/package.json", `"version":\s*"([^"]+)"`},
		{"../../android/app/build.gradle.kts", `versionName\s*=\s*"([^"]+)"`},
		{"../../android/wear/build.gradle.kts", `versionName\s*=\s*"([^"]+)"`},
		{"../../CHANGELOG.md", `(?m)^## \[([^\]]+)\]`}, // the newest entry is the first one
	}
	for _, c := range cases {
		m := regexp.MustCompile(c.pattern).FindStringSubmatch(read(t, c.file))
		if m == nil {
			t.Errorf("%s: no version found", c.file)
		} else if m[1] != Version {
			t.Errorf("%s says %s, but internal/version says %s", c.file, m[1], Version)
		}
	}
}
