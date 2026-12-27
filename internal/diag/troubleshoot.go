package diag

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"networktoolkit/internal/model"
	"networktoolkit/internal/platform"
)

// Troubleshoot works up the layers by itself: adapter, address, router,
// Internet, DNS, web, proxy, quality and an optional destination. It only
// reads settings and sends ordinary probes; it never changes anything.
// What it saw is kept apart (troubleFacts) from what it concludes
// (troubleSteps, troubleVerdict), so every conclusion can be tested without
// a network.

const (
	// Windows' own connectivity check uses this name and page.
	troubleName = "www.msftconnecttest.com"
	troubleURL  = "http://" + troubleName + "/connecttest.txt"
	troubleBody = "Microsoft Connect Test"
	// A DNS filter can block that one name, so a second one is asked before
	// DNS itself is blamed.
	troubleOtherName = "example.com"
	troublePing      = "1.1.1.1"
	// troublePublicDNS is asked only after this computer's own servers failed.
	troublePublicDNS = "1.1.1.1"
	troubleClockSkew = 5 * time.Minute
)

var troubleInternet = []string{"1.1.1.1:443", "8.8.8.8:443"}
var troubleInternet6 = []string{"[2606:4700:4700::1111]:443", "[2001:4860:4860::8888]:443"}
var troublePorts = []int{443, 80, 22, 3389, 445}

// TroubleStep is one check. Status is success, warning, error, info,
// skipped, or running in a progress event; a later event with the same ID
// replaces an earlier one.
type TroubleStep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// TroubleAction is one thing to try. Page and Target name the tool that
// helps with it, when there is one.
type TroubleAction struct {
	Text   string `json:"text"`
	Label  string `json:"label,omitempty"`
	Page   string `json:"page,omitempty"`
	Target string `json:"target,omitempty"`
}

// TroubleVerdict is the conclusion: Status is ok, warning or problem.
type TroubleVerdict struct {
	Status  string          `json:"status"`
	Title   string          `json:"title"`
	Cause   string          `json:"cause"`
	Actions []TroubleAction `json:"actions"`
}

type troubleAdapter struct {
	Name, Description, Type string
	Index, Index6           int
	Up, Duplicate           bool
	DHCP, DHCPKnown         bool
	Addresses               []netip.Prefix
	DNS, Gateways           []string
}

func (a *troubleAdapter) label() string {
	if a.Name == "" {
		return orDefault(a.Description, "network adapter")
	}
	return a.Name
}

func (a *troubleAdapter) wireless() bool {
	return a.Type == "Wi-Fi" || strings.Contains(strings.ToLower(a.Name+" "+a.Description), "wi-fi") || strings.Contains(strings.ToLower(a.Description), "wireless")
}

// usable returns the addresses that can carry traffic past the local link.
func (a *troubleAdapter) usable() (v4, v6 []netip.Prefix, selfAssigned bool) {
	for _, p := range a.Addresses {
		ip := p.Addr().Unmap()
		switch {
		case ip.IsUnspecified() || ip.IsLoopback():
		case ip.Is4() && ip.IsLinkLocalUnicast():
			selfAssigned = true
		case ip.Is4():
			v4 = append(v4, p)
		case !ip.IsLinkLocalUnicast():
			v6 = append(v6, p)
		}
	}
	return
}

func (a *troubleAdapter) onLink(address string) bool {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return false
	}
	if ip.IsLinkLocalUnicast() {
		return true
	}
	for _, p := range a.Addresses {
		if p.Contains(ip.Unmap().WithZone("")) {
			return true
		}
	}
	return false
}

type troubleDNS struct {
	Server   string
	Answered bool // any well-formed reply
	Resolved bool // the reply held an address
	Code     string
}

type troubleWeb struct {
	Reached bool // some HTTP answer arrived
	Genuine bool // and it was the expected page
	Status  int
	Skew    time.Duration // this computer's clock minus the server's
	Err     string
}

type troubleTarget struct {
	Host      string
	Port      int
	Literal   bool
	NotFound  bool
	LookupErr string
	Address   string
	Local     bool // on this computer's own network
	Neighbor  bool // its hardware address answered
	Ping      Statistics
	Ports     []PortResult
	LastHop   string
	LastHopN  int
	Traced    bool
}

func (t *troubleTarget) label() string {
	if t.Port > 0 {
		return net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	}
	return t.Host
}

func (t *troubleTarget) with(state string) *PortResult {
	for i := range t.Ports {
		if t.Ports[i].State == state {
			return &t.Ports[i]
		}
	}
	return nil
}

// reached: the destination works as far as this check can tell. With a port
// it must accept connections; without one any reply counts.
func (t *troubleTarget) reached() bool {
	if t.Port > 0 {
		return t.with("open") != nil
	}
	return t.responded()
}

func (t *troubleTarget) responded() bool {
	return t.Ping.Received > 0 || t.with("open") != nil || t.with("closed") != nil
}

type troubleFacts struct {
	Adapter          *troubleAdapter // the one Windows uses, or the best candidate
	Routed           bool            // Windows has a route to the Internet
	Down             []*troubleAdapter
	SystemErr        string
	Gateway          string
	GatewayPing      Statistics
	GatewayNeighbor  bool
	DirectOK         bool
	DirectVia        string
	DNS              []troubleDNS
	SystemDNS        bool
	TestNameBlocked  bool // DNS works, but not for the test page's name
	PublicDNS        *troubleDNS
	Web              troubleWeb
	Proxy            platform.SystemProxy
	ProxyOK          bool
	ProxyErr         string
	LossGateway      Statistics
	LossInternet     Statistics
	QualityMeasured  bool
	InternetLastHop  string
	InternetLastHopN int
	Target           *troubleTarget
}

func (f *troubleFacts) internet() bool { return f.DirectOK || f.Web.Reached }

func (f *troubleFacts) dnsOK() bool { return f.SystemDNS }

// troubleProbes are the operations that touch the system or the network.
type troubleProbes struct {
	system    func(context.Context) (map[string]any, error)
	ping      func(context.Context, string, time.Duration, int) (platform.PingReply, error)
	neighbors func(context.Context) ([]platform.Neighbor, error)
	routeIP   func() netip.Addr
	dial      func(context.Context, string, int, time.Duration) PortResult
	resolve   func(context.Context, string, time.Duration) ([]string, error)
	askDNS    func(context.Context, string, string, time.Duration) ([]DNSRecord, string, error)
	web       func(context.Context, string, time.Duration) troubleWeb
	proxy     func() platform.SystemProxy
	pause     func(context.Context, time.Duration) error
}

func systemTroubleProbes() troubleProbes {
	return troubleProbes{system: platform.System, ping: platform.Ping, neighbors: platform.Neighbors, routeIP: internetRouteAddress,
		dial: dialPort, resolve: resolveHost,
		askDNS: func(ctx context.Context, server, name string, timeout time.Duration) ([]DNSRecord, string, error) {
			return wireLookup(ctx, name, dnsTypes["A"], server, timeout)
		},
		web: fetchTroublePage, proxy: platform.ReadSystemProxy, pause: pause}
}

// internetRouteAddress is the local address the system would use to reach
// the Internet. Connecting a UDP socket picks the route and sends nothing.
func internetRouteAddress() netip.Addr {
	for _, endpoint := range []string{"1.1.1.1:53", "[2606:4700:4700::1111]:53"} {
		conn, err := net.Dial("udp", endpoint)
		if err != nil {
			continue
		}
		address := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr()
		conn.Close()
		if address.IsValid() && !address.IsLoopback() && !address.IsUnspecified() {
			return address.Unmap().WithZone("")
		}
	}
	return netip.Addr{}
}

func fetchTroublePage(ctx context.Context, address string, timeout time.Duration) troubleWeb {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return troubleWeb{Err: err.Error()}
	}
	request.Header.Set("Cache-Control", "no-cache")
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return troubleWeb{Err: err.Error()}
	}
	defer response.Body.Close()
	now := time.Now()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	out := troubleWeb{Reached: true, Status: response.StatusCode}
	out.Genuine = response.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) == troubleBody
	if date, err := http.ParseTime(response.Header.Get("Date")); err == nil && out.Genuine && response.Header.Get("Age") == "" {
		out.Skew = now.Sub(date)
	}
	return out
}

// parseTroubleTarget reads host, host:port or [IPv6]:port.
func parseTroubleTarget(raw string) (*troubleTarget, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	host, port := raw, 0
	if _, err := netip.ParseAddr(raw); err != nil {
		if h, p, err := net.SplitHostPort(raw); err == nil {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return nil, errors.New("the port must be between 1 and 65535")
			}
			host, port = h, n
		}
	}
	host, err := validateHost(host)
	if err != nil {
		return nil, err
	}
	ip, err := netip.ParseAddr(host)
	if err == nil && (ip.IsUnspecified() || ip.IsMulticast() || ip.Unmap().String() == "255.255.255.255") {
		return nil, errors.New("enter the address of one device")
	}
	return &troubleTarget{Host: host, Port: port, Literal: err == nil}, nil
}

func textList(v any) []string {
	list, _ := v.([]string)
	return list
}

func readTroubleAdapters(system map[string]any) []*troubleAdapter {
	rows, _ := system["interfaces"].([]map[string]any)
	var out []*troubleAdapter
	for _, row := range rows {
		if loop, _ := row["loopback"].(bool); loop {
			continue
		}
		a := &troubleAdapter{DNS: textList(row["dns"]), Gateways: textList(row["gateways"])}
		a.Name, _ = row["name"].(string)
		a.Description, _ = row["description"].(string)
		a.Type, _ = row["type"].(string)
		a.Index, _ = row["index"].(int)
		a.Index6, _ = row["ipv6Index"].(int)
		a.Up, _ = row["up"].(bool)
		a.DHCP, a.DHCPKnown = row["dhcpEnabled"].(bool)
		duplicate := map[string]bool{}
		details, _ := row["addressDetails"].([]map[string]any)
		for _, d := range details {
			if d["state"] == "duplicate" {
				a.Duplicate = true
				duplicate[fmt.Sprint(d["address"])] = true
			}
		}
		for _, text := range textList(row["addresses"]) {
			host, bits, _ := strings.Cut(text, "/")
			ip, err := netip.ParseAddr(host)
			n, bitsErr := strconv.Atoi(bits)
			if err != nil || bitsErr != nil || duplicate[host] {
				continue
			}
			if p := netip.PrefixFrom(ip.WithZone(""), n); p.IsValid() {
				a.Addresses = append(a.Addresses, p)
			}
		}
		out = append(out, a)
	}
	return out
}

var virtualAdapter = regexp.MustCompile(`(?i)hyper-v|vethernet|vmware|virtualbox|\bwsl\b|docker|\bveth|virbr|npcap|loopback|bluetooth|wi-fi direct|teredo|isatap|6to4|wan miniport|kernel debug`)

func (a *troubleAdapter) virtual() bool {
	return virtualAdapter.MatchString(a.Name + " " + a.Description)
}

// chooseTroubleAdapter finds the adapter that carries Internet traffic: the
// owner of the route's source address, else the most likely connected one.
// Virtual switches of an unplugged computer stay up, so without a route a
// virtual adapter is never taken for the connection.
func chooseTroubleAdapter(adapters []*troubleAdapter, route netip.Addr) (chosen *troubleAdapter, routed bool, down []*troubleAdapter) {
	best := -1
	for _, a := range adapters {
		if !a.Up {
			if !a.virtual() {
				down = append(down, a)
			}
			continue
		}
		for _, p := range a.Addresses {
			if route.IsValid() && p.Addr().Unmap() == route {
				return a, true, nil
			}
		}
		if a.virtual() && len(a.Gateways) == 0 {
			continue
		}
		v4, v6, _ := a.usable()
		score := 0
		if len(a.Gateways) > 0 {
			score += 4
		}
		if len(v4)+len(v6) > 0 {
			score += 2
		}
		if !a.virtual() {
			score++
		}
		if score > best {
			chosen, best = a, score
		}
	}
	return chosen, false, down
}

func (p troubleProbes) pings(ctx context.Context, address string, count int, gap time.Duration, timeout time.Duration) Statistics {
	var samples []platform.PingReply
	for i := 0; i < count && ctx.Err() == nil; i++ {
		if i > 0 && p.pause(ctx, gap) != nil {
			break
		}
		reply, err := p.ping(ctx, address, timeout, 128)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			reply.Success = false
		}
		samples = append(samples, reply)
	}
	return statistics(samples)
}

// neighborAnswered: the device's hardware address was confirmed just now, so
// it is present on the local network even when it ignores ping.
func (p troubleProbes) neighborAnswered(ctx context.Context, address string, adapter *troubleAdapter) bool {
	want, err := netip.ParseAddr(address)
	if err != nil {
		return false
	}
	rows, _ := p.neighbors(ctx)
	for _, row := range rows {
		ip, err := netip.ParseAddr(row.Address)
		if err != nil || ip.WithZone("") != want.WithZone("") || row.MAC == "" {
			continue
		}
		if adapter != nil && row.InterfaceIndex != 0 && row.InterfaceIndex != adapter.Index && row.InterfaceIndex != adapter.Index6 {
			continue
		}
		switch strings.ToLower(row.State) {
		case "reachable", "permanent":
			return true
		}
	}
	return false
}

// lastHop follows the path until the destination answers or three hops in a
// row stay silent, and returns the last router that answered.
func (p troubleProbes) lastHop(ctx context.Context, address string) (string, int) {
	last, lastN, silent := "", 0, 0
	for ttl := 1; ttl <= 15 && silent < 3 && ctx.Err() == nil; ttl++ {
		reply, err := p.ping(ctx, address, time.Second, ttl)
		if err != nil || reply.Address == "" {
			silent++
			continue
		}
		silent, last, lastN = 0, reply.Address, ttl
		if reply.Success || reply.Status == "unreachable" {
			break
		}
	}
	return last, lastN
}

func (p troubleProbes) direct(ctx context.Context, v6 bool) (bool, string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	endpoints := troubleInternet
	if v6 {
		endpoints = append(append([]string(nil), endpoints...), troubleInternet6...)
	}
	answers := make(chan string, len(endpoints)+1)
	for _, endpoint := range endpoints {
		go func() {
			host, port, _ := net.SplitHostPort(endpoint)
			n, _ := strconv.Atoi(port)
			if r := p.dial(ctx, host, n, 3*time.Second); r.State == "open" {
				answers <- host
				return
			}
			answers <- ""
		}()
	}
	go func() {
		if s := p.pings(ctx, troublePing, 2, 100*time.Millisecond, 1500*time.Millisecond); s.Received > 0 {
			answers <- troublePing
			return
		}
		answers <- ""
	}()
	for range len(endpoints) + 1 {
		if via := <-answers; via != "" {
			return true, via
		}
	}
	return false, ""
}

func (p troubleProbes) checkDNS(ctx context.Context, f *troubleFacts, servers []string) {
	f.DNS = make([]troubleDNS, len(servers))
	var wait sync.WaitGroup
	for i, server := range servers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			f.DNS[i] = p.ask(ctx, server)
		}()
	}
	if _, err := p.resolve(ctx, troubleName, 6*time.Second); err == nil {
		f.SystemDNS = true
	} else if _, other := p.resolve(ctx, troubleOtherName, 6*time.Second); other == nil {
		f.SystemDNS, f.TestNameBlocked = true, true
	}
	wait.Wait()
}

func (p troubleProbes) ask(ctx context.Context, server string) troubleDNS {
	out := troubleDNS{Server: server}
	for _, name := range []string{troubleName, troubleOtherName} {
		// One lost UDP packet is not a broken server: ask a second time.
		answered := false
		for range 2 {
			rows, code, err := p.askDNS(ctx, server, name, 2*time.Second)
			if code == "" && err != nil {
				continue
			}
			answered, out.Answered, out.Code = true, true, code
			for _, r := range rows {
				if r.Type == "A" || r.Type == "CNAME" {
					out.Resolved = code == "NOERROR"
				}
			}
			break
		}
		if out.Resolved || !answered {
			break
		}
	}
	return out
}

func (p troubleProbes) checkTarget(ctx context.Context, f *troubleFacts) {
	t := f.Target
	addresses, err := p.resolve(ctx, t.Host, 6*time.Second)
	if err != nil {
		t.LookupErr = err.Error()
		var dnsErr *net.DNSError
		t.NotFound = errors.As(err, &dnsErr) && dnsErr.IsNotFound
		return
	}
	t.Address = addresses[0]
	t.Local = f.Adapter != nil && f.Adapter.onLink(t.Address)
	ports := troublePorts
	if t.Port > 0 {
		ports = []int{t.Port}
	}
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		t.Ping = p.pings(ctx, t.Address, 3, 200*time.Millisecond, 1500*time.Millisecond)
	}()
	t.Ports = make([]PortResult, len(ports))
	for i, port := range ports {
		wait.Add(1)
		go func() {
			defer wait.Done()
			t.Ports[i] = p.dial(ctx, t.Address, port, 3*time.Second)
		}()
	}
	wait.Wait()
	if t.responded() || ctx.Err() != nil {
		return
	}
	if t.Local {
		t.Neighbor = p.neighborAnswered(ctx, t.Address, f.Adapter)
		return
	}
	t.Traced = true
	t.LastHop, t.LastHopN = p.lastHop(ctx, t.Address)
}

func troubleshoot(ctx context.Context, req model.Request, emit model.Emit) (model.Result, error) {
	return runTroubleshoot(ctx, req, emit, systemTroubleProbes())
}

func runTroubleshoot(ctx context.Context, req model.Request, emit model.Emit, p troubleProbes) (model.Result, error) {
	target, err := parseTroubleTarget(req.Target)
	if err != nil {
		return model.Result{}, err
	}
	start := time.Now()
	f := &troubleFacts{Target: target}
	var steps []TroubleStep
	running := func(id string) {
		event(emit, "step", "info", troubleNames[id]+"...", TroubleStep{ID: id, Name: troubleNames[id], Status: "running"})
	}
	// done records and announces the steps the facts now settle.
	done := func(ids ...string) {
		for _, s := range troubleSteps(f, ids) {
			steps = append(steps, s)
			level := s.Status
			if level == "skipped" {
				level = "info"
			}
			event(emit, "step", level, s.Name+": "+s.Detail, s)
		}
	}
	result := func(verdict *TroubleVerdict) model.Result {
		data := map[string]any{"target": req.Target, "steps": steps, "elapsedMs": ms(time.Since(start)),
			"note": "Checks run from this computer and change nothing. A device or firewall can ignore a test on purpose, so the cause given is the most likely one, not proof."}
		summary := "Stopped before the checks finished"
		if verdict != nil {
			data["verdict"] = verdict
			summary = verdict.Title
		}
		return model.Result{Summary: summary, Data: data}
	}

	running("adapter")
	system, err := p.system(ctx)
	if err != nil {
		f.SystemErr = err.Error()
	}
	f.Adapter, f.Routed, f.Down = chooseTroubleAdapter(readTroubleAdapters(system), p.routeIP())
	f.Proxy = p.proxy()
	done("adapter", "address")
	if err := ctx.Err(); err != nil {
		return result(nil), err
	}
	order := []string{"gateway", "internet", "dns", "web", "proxy", "quality", "target"}
	if f.Adapter == nil {
		done(order...)
		v := troubleVerdict(f)
		return result(&v), nil
	}

	running("gateway")
	for _, g := range f.Adapter.Gateways {
		// IPv4 first: it is what most local equipment answers on.
		if ip, err := netip.ParseAddr(g); err == nil && (f.Gateway == "" || ip.Unmap().Is4()) {
			f.Gateway = g
			if ip.Unmap().Is4() {
				break
			}
		}
	}
	if f.Gateway != "" {
		f.GatewayPing = p.pings(ctx, f.Gateway, 3, 200*time.Millisecond, time.Second)
		if f.GatewayPing.Received == 0 {
			f.GatewayNeighbor = p.neighborAnswered(ctx, f.Gateway, f.Adapter)
		}
	}
	if err := ctx.Err(); err != nil {
		return result(nil), err
	}

	// A silent router can still pass traffic, and a network can block the
	// direct test addresses yet allow the web, so the router, Internet, DNS
	// and web steps are settled together.
	running("internet")
	_, v6, _ := f.Adapter.usable()
	f.DirectOK, f.DirectVia = p.direct(ctx, len(v6) > 0)
	running("dns")
	p.checkDNS(ctx, f, troubleDNSServers(f.Adapter, system))
	if ctx.Err() == nil && f.SystemDNS && !f.TestNameBlocked {
		running("web")
		f.Web = p.web(ctx, troubleURL, 6*time.Second)
	}
	if ctx.Err() == nil && !f.SystemDNS && f.DirectOK {
		answer := p.ask(ctx, troublePublicDNS)
		f.PublicDNS = &answer
	}
	if ctx.Err() == nil && !f.internet() && f.gatewayAnswers() {
		f.InternetLastHop, f.InternetLastHopN = p.lastHop(ctx, troublePing)
	}
	if err := ctx.Err(); err != nil {
		return result(nil), err
	}
	done("gateway", "internet", "dns", "web")

	if f.Proxy.Server != "" {
		running("proxy")
		p.checkProxy(ctx, f)
	}
	if err := ctx.Err(); err != nil {
		return result(nil), err
	}
	done("proxy")

	if f.DirectOK {
		running("quality")
		var wait sync.WaitGroup
		if f.GatewayPing.Received > 0 {
			wait.Add(1)
			go func() {
				defer wait.Done()
				f.LossGateway = p.pings(ctx, f.Gateway, 15, 200*time.Millisecond, time.Second)
			}()
		}
		f.LossInternet = p.pings(ctx, troublePing, 15, 200*time.Millisecond, time.Second)
		wait.Wait()
		f.QualityMeasured = true
	}
	if err := ctx.Err(); err != nil {
		return result(nil), err
	}
	done("quality")

	if f.Target != nil {
		running("target")
		p.checkTarget(ctx, f)
		if err := ctx.Err(); err != nil {
			return result(nil), err
		}
		done("target")
	}
	v := troubleVerdict(f)
	level := map[string]string{"ok": "success", "warning": "warning", "problem": "error"}[v.Status]
	event(emit, "verdict", level, v.Title+". "+v.Cause, v)
	return result(&v), nil
}

func (p troubleProbes) checkProxy(ctx context.Context, f *troubleFacts) {
	host, port, err := net.SplitHostPort(f.Proxy.Server)
	if err != nil {
		host, port = f.Proxy.Server, "80"
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		f.ProxyErr = "the address is not valid"
		return
	}
	r := p.dial(ctx, host, n, 3*time.Second)
	f.ProxyOK, f.ProxyErr = r.State == "open", r.State
}

// troubleDNSServers lists the adapter's servers, else the system's, without
// the fec0:: placeholders Windows shows when IPv6 has no DNS server.
func troubleDNSServers(a *troubleAdapter, system map[string]any) []string {
	list := a.DNS
	if len(list) == 0 {
		list = textList(system["dnsServers"])
	}
	var out []string
	for _, s := range list {
		if !strings.HasPrefix(strings.ToLower(s), "fec0:") && len(out) < 4 {
			out = append(out, s)
		}
	}
	return out
}

func (f *troubleFacts) gatewayAnswers() bool {
	return f.GatewayPing.Received > 0 || f.GatewayNeighbor
}

func orDefault(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
