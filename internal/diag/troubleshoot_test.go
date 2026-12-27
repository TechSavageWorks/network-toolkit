package diag

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/model"
	"networktoolkit/internal/platform"
)

// troubleNet is a made-up network (documentation addresses only). Its zero
// changes describe a healthy computer.
type troubleNet struct {
	adapters   []map[string]any
	route      string
	silent     map[string]bool // addresses that ignore ping
	present    map[string]bool // addresses the neighbor cache confirms
	open       map[string]string
	noDirect   bool
	names      map[string][]string
	dnsDead    bool
	dnsRefuses bool
	dnsFilter  bool // the test page's name alone is blocked
	isolated   bool // every server says Internet names do not exist
	publicDead bool
	web        troubleWeb
	proxy      platform.SystemProxy
	loseEvery  map[string]int
	hops       []string

	mu    sync.Mutex
	count map[string]int
}

func ethernet(change func(map[string]any)) []map[string]any {
	row := map[string]any{"index": 7, "name": "Ethernet", "description": "Example Gigabit Adapter", "type": "Ethernet", "up": true, "loopback": false,
		"dhcpEnabled": true, "addresses": []string{"192.0.2.25/24"}, "gateways": []string{"192.0.2.1"}, "dns": []string{"192.0.2.53"}}
	if change != nil {
		change(row)
	}
	return []map[string]any{row}
}

func healthyNet() *troubleNet {
	return &troubleNet{adapters: ethernet(nil), route: "192.0.2.25", silent: map[string]bool{}, present: map[string]bool{}, open: map[string]string{},
		names: map[string][]string{troubleName: {"198.51.100.10"}}, web: troubleWeb{Reached: true, Genuine: true, Status: 200}, loseEvery: map[string]int{}, count: map[string]int{}}
}

func (n *troubleNet) probes() troubleProbes {
	return troubleProbes{
		system: func(context.Context) (map[string]any, error) { return map[string]any{"interfaces": n.adapters}, nil },
		ping: func(_ context.Context, address string, _ time.Duration, ttl int) (platform.PingReply, error) {
			n.mu.Lock()
			defer n.mu.Unlock()
			if ttl <= len(n.hops) {
				return platform.PingReply{Address: n.hops[ttl-1], Status: "ttl_expired"}, nil
			}
			n.count[address]++
			if n.silent[address] || address == troublePing && n.noDirect || n.loseEvery[address] > 0 && n.count[address]%n.loseEvery[address] == 0 {
				return platform.PingReply{Status: "timeout"}, nil
			}
			return platform.PingReply{Address: address, Success: true, RTTMs: 4}, nil
		},
		neighbors: func(context.Context) ([]platform.Neighbor, error) {
			var rows []platform.Neighbor
			for a := range n.present {
				rows = append(rows, platform.Neighbor{Address: a, MAC: "02:00:5e:00:53:01", State: "reachable", InterfaceIndex: 7})
			}
			return append(rows, platform.Neighbor{Address: "192.0.2.77", MAC: "02:00:5e:00:53:02", State: "stale", InterfaceIndex: 7}), nil
		},
		routeIP: func() netip.Addr { a, _ := netip.ParseAddr(n.route); return a },
		dial: func(_ context.Context, host string, port int, _ time.Duration) PortResult {
			state := "timeout"
			if (host == "1.1.1.1" || host == "8.8.8.8") && !n.noDirect {
				state = "open"
			}
			if s := n.open[net.JoinHostPort(host, itoaPort(port))]; s != "" {
				state = s
			}
			return PortResult{Port: port, State: state}
		},
		resolve: func(_ context.Context, host string, _ time.Duration) ([]string, error) {
			if _, err := netip.ParseAddr(host); err == nil {
				return []string{host}, nil
			}
			if n.dnsDead || n.dnsRefuses {
				return nil, errors.New("lookup failed")
			}
			if n.dnsFilter && host == troubleOtherName {
				return []string{"198.51.100.20"}, nil
			}
			if n.isolated || n.dnsFilter {
				return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
			}
			if list := n.names[host]; list != nil {
				return list, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		askDNS: func(_ context.Context, server, name string, _ time.Duration) ([]DNSRecord, string, error) {
			public := server == troublePublicDNS
			if public && n.publicDead || !public && n.dnsDead {
				return nil, "", errors.New("timeout")
			}
			if !public && n.dnsRefuses {
				return nil, "SERVFAIL", nil
			}
			if n.isolated || n.dnsFilter && name == troubleName {
				return nil, "NXDOMAIN", nil
			}
			return []DNSRecord{{Name: name, Type: "A", Value: "198.51.100.10"}}, "NOERROR", nil
		},
		web:   func(context.Context, string, time.Duration) troubleWeb { return n.web },
		proxy: func() platform.SystemProxy { return n.proxy },
		pause: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
}

func itoaPort(n int) string { b, _ := json.Marshal(n); return string(b) }

func runTrouble(t *testing.T, n *troubleNet, target string) (TroubleVerdict, map[string]TroubleStep) {
	t.Helper()
	result, err := runTroubleshoot(context.Background(), model.Request{Tool: "troubleshoot", Target: target}, nil, n.probes())
	if err != nil {
		t.Fatal(err)
	}
	data := result.Data.(map[string]any)
	steps := map[string]TroubleStep{}
	for _, s := range data["steps"].([]TroubleStep) {
		if _, twice := steps[s.ID]; twice {
			t.Errorf("step %s is listed twice", s.ID)
		}
		if s.Detail == "" || s.Name == "" {
			t.Errorf("step %s has no text", s.ID)
		}
		steps[s.ID] = s
	}
	v := *data["verdict"].(*TroubleVerdict)
	if result.Summary != v.Title || v.Cause == "" || len(v.Actions) == 0 {
		t.Errorf("incomplete verdict %+v", v)
	}
	return v, steps
}

func TestTroubleshootNamesTheCause(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change      func(*troubleNet)
		target      string
		status      string
		title       string
		cause       string
		step, state string
	}{
		"healthy": {func(*troubleNet) {}, "", "ok", "No connection problem found", "all work", "quality", "success"},
		"unplugged, virtual switch still up": {func(n *troubleNet) {
			n.route = ""
			n.adapters = append(ethernet(func(r map[string]any) {
				r["up"], r["addresses"], r["gateways"] = false, []string{}, []string{}
			}), map[string]any{"index": 9, "name": "vEthernet (Default Switch)", "description": "Hyper-V Virtual Ethernet Adapter", "type": "Ethernet", "up": true, "loopback": false, "addresses": []string{"198.51.100.1/28"}, "gateways": []string{}, "dns": []string{}})
		}, "", "problem", "not connected", "No network adapter", "internet", "skipped"},
		"no DHCP": {func(n *troubleNet) {
			n.route = ""
			n.adapters = ethernet(func(r map[string]any) { r["addresses"], r["gateways"] = []string{"169.254.10.20/16"}, []string{} })
			n.noDirect, n.dnsDead = true, true
		}, "", "problem", "did not get an IP address", "no DHCP server", "address", "error"},
		"duplicate address": {func(n *troubleNet) {
			n.route = ""
			n.adapters = ethernet(func(r map[string]any) {
				r["addressDetails"] = []map[string]any{{"address": "192.0.2.25", "state": "duplicate"}}
			})
			n.noDirect, n.dnsDead = true, true
			n.silent["192.0.2.1"] = true
		}, "", "problem", "Another device uses", "same address", "address", "error"},
		"no gateway": {func(n *troubleNet) {
			n.route = ""
			n.adapters = ethernet(func(r map[string]any) { r["gateways"] = []string{} })
			n.noDirect, n.dnsDead = true, true
		}, "", "problem", "No router", "no way out", "gateway", "error"},
		"gateway in another subnet": {func(n *troubleNet) {
			n.adapters = ethernet(func(r map[string]any) { r["gateways"] = []string{"203.0.113.1"} })
			n.silent["203.0.113.1"], n.noDirect, n.dnsDead = true, true, true
		}, "", "problem", "does not match", "192.0.2.0/24", "gateway", "error"},
		"router off": {func(n *troubleNet) { n.silent["192.0.2.1"], n.noDirect, n.dnsDead = true, true, true },
			"", "problem", "The router does not answer", "may be off", "gateway", "error"},
		"router off, neighbor device answers": {func(n *troubleNet) { n.silent["192.0.2.1"], n.noDirect, n.dnsDead = true, true, true },
			"192.0.2.40", "problem", "The router does not answer", "Other devices on this network answer", "target", "success"},
		"router ignores ping": {func(n *troubleNet) { n.silent["192.0.2.1"] = true }, "", "ok", "No connection problem", "", "gateway", "success"},
		"provider down": {func(n *troubleNet) { n.noDirect, n.dnsDead = true, true },
			"", "problem", "the Internet does not", "nothing beyond it answers", "internet", "error"},
		"provider down, router hidden from ping": {func(n *troubleNet) {
			n.silent["192.0.2.1"], n.present["192.0.2.1"], n.noDirect, n.dnsDead = true, true, true, true
		}, "", "problem", "the Internet does not", "", "gateway", "success"},
		"provider down past the modem": {func(n *troubleNet) { n.noDirect, n.dnsDead, n.hops = true, true, []string{"192.0.2.1", "203.0.113.9"} },
			"", "problem", "the Internet does not", "stops after 203.0.113.9, 2 hops away", "internet", "error"},
		"DNS server dead":    {func(n *troubleNet) { n.dnsDead = true }, "", "problem", "names cannot be looked up", "a public DNS server answers normally", "dns", "error"},
		"DNS server refuses": {func(n *troubleNet) { n.dnsRefuses = true }, "", "problem", "names cannot be looked up", "answer but cannot find", "dns", "error"},
		"port 53 blocked":    {func(n *troubleNet) { n.dnsDead, n.publicDead = true, true }, "", "problem", "names cannot be looked up", "port 53", "web", "skipped"},
		"isolated DNS":       {func(n *troubleNet) { n.isolated = true }, "", "problem", "names cannot be looked up", "allow only its own names", "dns", "error"},
		"test site filtered": {func(n *troubleNet) { n.dnsFilter, n.web = true, troubleWeb{} }, "", "ok", "No connection problem", "blocks the test site", "web", "info"},
		"sign-in page": {func(n *troubleNet) { n.noDirect, n.web = true, troubleWeb{Reached: true, Status: 302} },
			"example.com", "problem", "sign in", "Guest", "web", "warning"},
		"direct addresses blocked, web works": {func(n *troubleNet) { n.noDirect = true }, "", "ok", "No connection problem", "", "internet", "success"},
		"web blocked":                         {func(n *troubleNet) { n.web = troubleWeb{Err: "refused"} }, "", "problem", "web pages do not load", "firewall", "web", "error"},
		"clock wrong":                         {func(n *troubleNet) { n.web.Skew = -72 * time.Hour }, "", "warning", "clock is wrong", "3 days slow", "web", "warning"},
		"dead proxy":                          {func(n *troubleNet) { n.proxy.Server = "192.0.2.80:8080" }, "", "problem", "proxy server does not answer", "192.0.2.80:8080", "proxy", "error"},
		"proxy network": {func(n *troubleNet) {
			n.proxy.Server, n.noDirect, n.web = "192.0.2.80:8080", true, troubleWeb{Err: "timeout"}
			n.open["192.0.2.80:8080"] = "open"
		}, "", "warning", "Direct Internet access is blocked", "proxy", "internet", "warning"},
		"loss at the provider": {func(n *troubleNet) { n.loseEvery[troublePing] = 4 }, "", "warning", "loses data", "beyond the router", "quality", "warning"},
		"loss on the local link": {func(n *troubleNet) { n.loseEvery[troublePing], n.loseEvery["192.0.2.1"] = 4, 4 },
			"", "warning", "loses data", "between this computer and the router", "quality", "warning"},

		"target works":          {func(n *troubleNet) { n.open["198.51.100.10:443"] = "open" }, troubleName + ":443", "ok", "can be reached", "", "target", "success"},
		"target works offline":  {func(n *troubleNet) { n.noDirect, n.dnsDead = true, true }, "192.0.2.40", "warning", "192.0.2.40 can be reached, but the Internet cannot", "", "target", "success"},
		"target misspelled":     {func(*troubleNet) {}, "nosuch.example.com", "problem", "does not exist", "no address", "target", "error"},
		"target service down":   {func(n *troubleNet) { n.open["192.0.2.40:3389"] = "closed" }, "192.0.2.40:3389", "problem", "nothing accepts connections on port 3389", "refused", "target", "error"},
		"target port filtered":  {func(*troubleNet) {}, "192.0.2.40:3389", "problem", "is on, but port 3389 does not answer", "firewall", "target", "error"},
		"target silent, local":  {func(n *troubleNet) { n.silent["192.0.2.40"], n.present["192.0.2.40"] = true, true }, "192.0.2.40", "warning", "does not respond", "switched on", "target", "warning"},
		"target off":            {func(n *troubleNet) { n.silent["192.0.2.77"] = true }, "192.0.2.77", "problem", "cannot be reached", "no device answers", "target", "error"},
		"target across the VPN": {func(n *troubleNet) { n.silent["10.9.8.7"] = true; n.hops = []string{"192.0.2.1"} }, "10.9.8.7", "problem", "cannot be reached", "VPN", "target", "error"},
		"target site down":      {func(n *troubleNet) { n.silent["198.51.100.10"] = true }, troubleName, "problem", "cannot be reached", "The Internet works from here", "target", "error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := healthyNet()
			c.change(n)
			v, steps := runTrouble(t, n, c.target)
			if v.Status != c.status || !strings.Contains(v.Title, c.title) || !strings.Contains(v.Cause, c.cause) {
				t.Errorf("verdict %+v, want %s %q %q", v, c.status, c.title, c.cause)
			}
			if got := steps[c.step]; got.Status != c.state {
				t.Errorf("step %s is %+v, want %s", c.step, got, c.state)
			}
		})
	}
}

func TestTroubleshootTargetForms(t *testing.T) {
	for raw, want := range map[string]string{"example.com": "example.com", "example.com:443": "example.com:443", "[2001:db8::5]:22": "[2001:db8::5]:22", "2001:db8::5": "2001:db8::5"} {
		got, err := parseTroubleTarget(raw)
		if err != nil || got.label() != want {
			t.Errorf("parseTroubleTarget(%q) = %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"example.com:0", "example.com:99999", "https://example.com/", "0.0.0.0", "224.0.0.1", "192.0.2.0/24"} {
		if _, err := parseTroubleTarget(raw); err == nil {
			t.Errorf("parseTroubleTarget(%q) was accepted", raw)
		}
	}
}

func TestTroubleshootStopsWithoutAVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := healthyNet().probes()
	p.proxy = func() platform.SystemProxy { cancel(); return platform.SystemProxy{} }
	result, err := runTroubleshoot(ctx, model.Request{}, nil, p)
	if !errors.Is(err, context.Canceled) || result.Data.(map[string]any)["verdict"] != nil || len(result.Data.(map[string]any)["steps"].([]TroubleStep)) != 2 {
		t.Fatalf("%+v, %v", result, err)
	}
}

func TestTroubleWebPage(t *testing.T) {
	mode := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "portal":
			http.Redirect(w, r, "http://192.0.2.1/login", http.StatusFound)
			return
		case "slow clock":
			w.Header().Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		}
		_, _ = w.Write([]byte(troubleBody))
	}))
	defer srv.Close()
	for _, c := range []struct {
		mode    string
		genuine bool
		wrong   bool
	}{{"", true, false}, {"portal", false, false}, {"slow clock", true, true}} {
		mode = c.mode
		got := fetchTroublePage(context.Background(), srv.URL, 2*time.Second)
		if !got.Reached || got.Genuine != c.genuine || (&troubleFacts{Web: got}).clockWrong() != c.wrong {
			t.Errorf("%q: %+v", c.mode, got)
		}
	}
}
