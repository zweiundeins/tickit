package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// ParseBaseURL checks a site's public URL (serve -base-url, FR-151.15): an
// absolute http or https URL with a host, maybe a path, and no user,
// query or fragment. It answers the URL without a trailing slash.
func ParseBaseURL(s string) (string, error) {
	u, err := url.Parse(s)
	switch {
	case err != nil:
		return "", fmt.Errorf("-base-url: %w", err)
	case u.Scheme != "http" && u.Scheme != "https":
		return "", fmt.Errorf("-base-url %q: the scheme is http or https", s)
	case u.Host == "" || u.Opaque != "":
		return "", fmt.Errorf("-base-url %q: no host", s)
	case u.User != nil:
		return "", fmt.Errorf("-base-url %q: a user or password", s)
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(s, "?#"):
		return "", fmt.Errorf("-base-url %q: a query or fragment", s)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// openAPIAt is the description with base as its server (FR-151.15), the
// one without a server when base is empty.
func openAPIAt(base string) json.RawMessage {
	if base == "" {
		return OpenAPI()
	}
	s := spec()
	s["servers"] = []any{oaMap{"url": base}}
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return b
}
