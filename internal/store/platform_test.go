package store

import (
	"reflect"
	"testing"
)

func TestPlatformLabels(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Mobile Safari/537.36":                   "Android · Chrome",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1": "iPhone · Safari",
		"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/120.0 Mobile/15E148 Safari/604.1":           "iPad · Chrome",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 Edg/130.0":                   "Windows · Edge",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7; rv:130.0) Gecko/20100101 Firefox/130.0":                                                  "Mac · Firefox",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36":                                       "Linux · Chrome",
		"Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 SamsungBrowser/24.0 Chrome/117.0 Mobile Safari/537.36":                                "Android · Samsung Internet",
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 Chrome/130.0 Safari/537.36":                                                  "Chromebook · Chrome",
		"Mozilla/5.0 (Windows NT 10.0)": "Windows",
		"SomethingElse Firefox/130.0":   "Firefox",
		"curl/8.5.0":                    "Unknown",
		"":                              "Unknown",
	}
	for ua, want := range cases {
		if got := platformOf(ua); got != want {
			t.Errorf("%q = %q, want %q", ua, got, want)
		}
	}
}

func TestPlatformsAreDistinctAndSorted(t *testing.T) {
	got := platformsOf([]string{"Mozilla/5.0 (iPhone) Safari/604.1", "curl/8", "Mozilla/5.0 (iPhone) Safari/604.1"})
	if want := []string{"Unknown", "iPhone · Safari"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := platformsOf(nil); got == nil || len(got) != 0 {
		t.Errorf("none must be an empty list, got %#v", got)
	}
}
