package devskin

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestIconUsesTheRedOneOnlyWhenThereIsOne(t *testing.T) {
	have := map[string]bool{"icons/dev/icon-192.png": true}
	exists := func(n string) bool { return have[n] }
	for in, want := range map[string]string{
		"icons/icon-192.png":     "icons/dev/icon-192.png",
		"icons/badge-96.png":     "icons/badge-96.png", // no red version: left alone
		"icons/dev/icon-192.png": "icons/dev/icon-192.png",
		"assets/index.js":        "assets/index.js",
		"manifest.webmanifest":   "manifest.webmanifest",
	} {
		if got := Icon(in, exists); got != want {
			t.Errorf("Icon(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestManifestIsRenamedAndNothingElseChanges(t *testing.T) {
	orig, err := os.ReadFile("../../web/public/manifest.webmanifest")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Manifest(orig)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	_ = json.Unmarshal(orig, &before)
	if err := json.Unmarshal(out, &after); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if after["name"] != Name || after["short_name"] != Name {
		t.Fatalf("not renamed: %v / %v", after["name"], after["short_name"])
	}
	// Everything but the two names must be what the real manifest says (the share target, icons, scope...).
	before["name"], before["short_name"] = Name, Name
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if !bytes.Equal(a, b) {
		t.Fatalf("something besides the names changed:\n%s\n%s", a, b)
	}
	if _, err := Manifest([]byte("{")); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestIndexIsMarkedAndRenamed(t *testing.T) {
	orig, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	out := string(Index(orig))
	for _, want := range []string{`<html lang="en" data-env="dev">`, `<title>ToDone Dev</title>`, `content="ToDone Dev"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(string(orig), "data-env") {
		t.Error("the real page must not carry the marker itself")
	}
	if strings.Count(out, "data-env") != 1 {
		t.Error("marker must appear exactly once")
	}
}

func TestExtensionManifestIsRenamed(t *testing.T) {
	out, err := ExtensionManifest([]byte(`{"name":"ToDone: save this page","action":{"default_title":"Save this page to ToDone"},"version":"1.3.0"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"ToDone Dev: save this page"`, `"Save this page to ToDone Dev"`, `"1.3.0"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if _, err := ExtensionManifest([]byte("not json")); err == nil {
		t.Error("a broken manifest was accepted")
	}
	// A manifest with no name or action is passed through, not an error.
	if _, err := ExtensionManifest([]byte(`{"version":"1"}`)); err != nil {
		t.Error(err)
	}
}
