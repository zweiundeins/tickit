package api

import "testing"

// FR-151.15: a base URL is an absolute http or https URL with a host and
// maybe a path; anything else is refused.
func TestParseBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://intranet:7106":            "http://intranet:7106",
		"https://tickit.example/":         "https://tickit.example",
		"https://tickit.example/tracker/": "https://tickit.example/tracker",
		"HTTPS://Tickit.example/a":        "https://Tickit.example/a",
	} {
		if got, err := ParseBaseURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "north:7106", "/tracker", "ftp://tickit.example", "https://", "https://u:p@tickit.example",
		"https://tickit.example/?a=1", "https://tickit.example/?", "https://tickit.example/#top", "mailto:a@example.com", "http://%zz"} {
		if got, err := ParseBaseURL(in); err == nil {
			t.Errorf("%q: %q, want an error", in, got)
		}
	}
}
