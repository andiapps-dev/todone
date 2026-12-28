// Package devskin makes the dev instance look different from the real one, subtly, so nobody mistakes one for the
// other: its own name, a red tick in the icon, and a marker on the page that the app's stylesheet turns into a red
// "Done". It is applied when the server is served as dev, so the SAME image that was tried on dev is the one that
// is released: there is no separate dev build to drift from what ships.
package devskin

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Name is what the dev instance is called on a phone's home screen and in the browser tab.
const Name = "ToDone Dev"

// IconDir holds the red variants of the icons, in the built app next to the normal ones.
const IconDir = "icons/dev/"

// Icon maps a request for an icon to the red version of it when there is one. Anything else is returned as it was.
func Icon(name string, exists func(string) bool) string {
	if !strings.HasPrefix(name, "icons/") || strings.HasPrefix(name, IconDir) {
		return name
	}
	if dev := IconDir + strings.TrimPrefix(name, "icons/"); exists(dev) {
		return dev
	}
	return name
}

// Manifest renames the installed app, so the two can sit side by side on one phone.
func Manifest(b []byte) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	m["name"] = Name
	m["short_name"] = Name
	return json.MarshalIndent(m, "", "  ")
}

// Index marks the page as dev (data-env, which the stylesheet reads) and renames it.
func Index(b []byte) []byte {
	for _, r := range [][2]string{
		{`<html lang="en">`, `<html lang="en" data-env="dev">`},
		{`<title>ToDone</title>`, `<title>` + Name + `</title>`},
		{`<meta name="apple-mobile-web-app-title" content="ToDone" />`, `<meta name="apple-mobile-web-app-title" content="` + Name + `" />`},
	} {
		b = bytes.Replace(b, []byte(r[0]), []byte(r[1]), 1)
	}
	return b
}

// ExtensionManifest renames the browser extension the dev instance hands out, so the two can be told apart in the
// toolbar and on the extensions page (the icons are swapped separately, by Icon).
func ExtensionManifest(b []byte) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if n, ok := m["name"].(string); ok {
		m["name"] = strings.Replace(n, "ToDone", Name, 1)
	}
	if a, ok := m["action"].(map[string]any); ok {
		if t, ok := a["default_title"].(string); ok {
			a["default_title"] = strings.Replace(t, "ToDone", Name, 1)
		}
	}
	return json.MarshalIndent(m, "", "  ")
}
