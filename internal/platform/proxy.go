package platform

import "strings"

// SystemProxy is the web proxy this user's Windows Internet settings name.
// It is read only; the toolkit's own probes always connect directly.
type SystemProxy struct {
	// Server is host:port of the manual proxy for secure pages, or "".
	Server string
	// Script says that an automatic configuration script chooses the proxy.
	// Its address is left out because it can carry private details.
	Script bool
}

// Configured reports whether any proxy setting is on.
func (p SystemProxy) Configured() bool { return p.Server != "" || p.Script }

// parseProxyServer reads the ProxyServer value: "host:port" for every
// protocol, or "http=host:port;https=host:port".
func parseProxyServer(value string) string {
	byScheme := map[string]string{}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ' ' }) {
		scheme, server, found := strings.Cut(part, "=")
		if !found {
			scheme, server = "", part
		}
		if _, rest, ok := strings.Cut(server, "://"); ok {
			server = rest
		}
		// A proxy address never needs a sign-in in it; drop one if present.
		if at := strings.LastIndexByte(server, '@'); at >= 0 {
			server = server[at+1:]
		}
		server = strings.TrimRight(server, "/")
		if scheme = strings.ToLower(scheme); byScheme[scheme] == "" {
			byScheme[scheme] = server
		}
	}
	for _, scheme := range []string{"https", "", "http"} {
		if byScheme[scheme] != "" {
			return byScheme[scheme]
		}
	}
	return ""
}
