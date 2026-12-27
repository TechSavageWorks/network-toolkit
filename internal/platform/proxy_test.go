package platform

import "testing"

func TestParseProxyServer(t *testing.T) {
	for value, want := range map[string]string{
		"":                                      "",
		"proxy.example.com:8080":                "proxy.example.com:8080",
		"http://proxy.example.com:8080/":        "proxy.example.com:8080",
		"http=192.0.2.1:80;https=192.0.2.2:443": "192.0.2.2:443",
		"ftp=192.0.2.3:21;http=192.0.2.1:80":    "192.0.2.1:80",
		"http://user:secret@192.0.2.9:3128":     "192.0.2.9:3128",
	} {
		if got := parseProxyServer(value); got != want {
			t.Errorf("parseProxyServer(%q) = %q, want %q", value, got, want)
		}
	}
}
