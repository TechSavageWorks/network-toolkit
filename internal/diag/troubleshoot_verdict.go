package diag

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
)

var troubleNames = map[string]string{"adapter": "Network adapter", "address": "IP address", "gateway": "Router (default gateway)",
	"internet": "Internet connection", "dns": "Name lookup (DNS)", "web": "Web access", "proxy": "Proxy server", "quality": "Connection quality", "target": "Destination"}

// troubleSteps describes the named checks from the facts.
func troubleSteps(f *troubleFacts, ids []string) []TroubleStep {
	var out []TroubleStep
	for _, id := range ids {
		status, detail := f.step(id)
		if status == "" {
			continue
		}
		out = append(out, TroubleStep{ID: id, Name: troubleNames[id], Status: status, Detail: detail})
	}
	return out
}

func (f *troubleFacts) step(id string) (status, detail string) {
	if f.Adapter == nil && id != "adapter" {
		if id == "proxy" || id == "target" && f.Target == nil {
			return "", ""
		}
		return "skipped", "Not tested because there is no network connection"
	}
	switch id {
	case "adapter":
		return f.adapterStep()
	case "address":
		return f.addressStep()
	case "gateway":
		return f.gatewayStep()
	case "internet":
		switch {
		case f.DirectOK:
			return "success", "Reached the Internet (" + f.DirectVia + ")"
		case f.signInPage():
			return "warning", "Only a sign-in page or web filter answers"
		case f.Web.Reached:
			return "success", "Web traffic gets through; the direct test addresses are blocked on this network"
		case f.Proxy.Configured():
			return "warning", "No direct connection. This computer uses a proxy, so that can be normal"
		case f.InternetLastHop != "":
			return "error", fmt.Sprintf("No reply from the Internet. The last device to answer was %s, %s from this computer", f.InternetLastHop, count(f.InternetLastHopN, "hop"))
		}
		return "error", "No reply from any Internet test address"
	case "dns":
		return f.dnsStep()
	case "web":
		switch {
		case f.TestNameBlocked:
			return "info", "Not tested because DNS on this network blocks the test site"
		case !f.SystemDNS:
			return "skipped", "Not tested because the test site's name could not be looked up"
		case f.Web.Genuine && f.clockWrong():
			return "warning", "Web pages load, but this computer's clock is " + skewText(f.Web.Skew)
		case f.Web.Genuine:
			return "success", "The test page loaded correctly"
		case f.Web.Reached:
			return "warning", fmt.Sprintf("A different page answered (HTTP %d), as a sign-in page or web filter does", f.Web.Status)
		case f.Proxy.Configured():
			return "warning", "The test page did not load directly. This computer uses a proxy, so that can be normal"
		}
		return "error", "The test page did not load"
	case "proxy":
		switch {
		case f.Proxy.Server != "" && f.ProxyOK:
			return "success", f.Proxy.Server + " accepts connections"
		case f.Proxy.Server != "":
			return "error", f.Proxy.Server + " does not accept connections (" + orDefault(f.ProxyErr, "no answer") + ")"
		case f.Proxy.Script:
			return "info", "An automatic configuration script chooses the proxy; the script was not tested"
		}
		return "", ""
	case "quality":
		if !f.QualityMeasured {
			return "skipped", "Not tested because there is no direct Internet connection"
		}
		if f.LossInternet.Received == 0 {
			return "info", "The Internet test address does not answer ping, so loss could not be measured"
		}
		detail = fmt.Sprintf("%.0f%% of replies lost, %.0f ms average delay", f.LossInternet.LossPercent, *f.LossInternet.AvgMs)
		if f.lossy() || f.slow() {
			return "warning", detail
		}
		return "success", detail
	case "target":
		return f.targetStep()
	}
	return "", ""
}

// signInPage: something other than the test site answered in its place.
func (f *troubleFacts) signInPage() bool { return f.Web.Reached && !f.Web.Genuine }

func (f *troubleFacts) lossy() bool {
	return f.QualityMeasured && f.LossInternet.Received > 0 && f.LossInternet.Lost >= 2
}

func (f *troubleFacts) slow() bool {
	return f.QualityMeasured && f.LossInternet.AvgMs != nil && *f.LossInternet.AvgMs >= 250
}

func (f *troubleFacts) clockWrong() bool {
	return f.Web.Skew > troubleClockSkew || f.Web.Skew < -troubleClockSkew
}

func skewText(d time.Duration) string {
	direction := "fast"
	if d < 0 {
		d, direction = -d, "slow"
	}
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%.0f days %s", d.Hours()/24, direction)
	case d >= 2*time.Hour:
		return fmt.Sprintf("%.0f hours %s", d.Hours(), direction)
	}
	return fmt.Sprintf("%.0f minutes %s", d.Minutes(), direction)
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func (f *troubleFacts) adapterStep() (string, string) {
	if f.Adapter != nil {
		detail := f.Adapter.label() + " is connected"
		if d := f.Adapter.Description; d != "" && !strings.EqualFold(d, f.Adapter.label()) {
			detail += " (" + d + ")"
		}
		return "success", detail
	}
	if f.SystemErr != "" && len(f.Down) == 0 {
		return "error", "The network adapters could not be read: " + f.SystemErr
	}
	if len(f.Down) == 0 {
		return "error", "No network adapter is available"
	}
	names := make([]string, 0, len(f.Down))
	for _, a := range f.Down {
		names = append(names, a.label())
	}
	return "error", "Not connected: " + strings.Join(names, ", ")
}

func (f *troubleFacts) addressStep() (string, string) {
	v4, v6, self := f.Adapter.usable()
	how := ""
	if f.Adapter.DHCPKnown {
		how = ", set by hand"
		if f.Adapter.DHCP {
			how = ", from DHCP"
		}
	}
	switch {
	case f.Adapter.Duplicate && len(v4) == 0:
		return "error", "Another device already uses this computer's address"
	case len(v4) > 0:
		return "success", v4[0].String() + how
	case self:
		return "error", "Only a self-assigned 169.254 address, so no DHCP server answered"
	case len(v6) > 0:
		return "success", v6[0].String() + " (IPv6 only)"
	}
	return "error", "This adapter has no usable IP address"
}

func (f *troubleFacts) noAddress() bool {
	v4, v6, _ := f.Adapter.usable()
	return len(v4)+len(v6) == 0
}

func (f *troubleFacts) gatewayStep() (string, string) {
	switch {
	case f.Gateway == "" && f.Routed:
		return "info", "This connection has no router address, as is normal for a VPN or mobile connection"
	case f.Gateway == "":
		return "error", "No router address is set, so only the local network can be reached"
	case f.GatewayPing.Received > 0:
		return "success", fmt.Sprintf("%s answers in %.0f ms", f.Gateway, *f.GatewayPing.AvgMs)
	case f.GatewayNeighbor:
		return "success", f.Gateway + " is present but ignores ping"
	case f.internet():
		return "success", f.Gateway + " ignores ping but passes traffic"
	}
	return "error", f.Gateway + " does not answer"
}

func (f *troubleFacts) dnsStep() (string, string) {
	var good, silent, refused []string
	for _, d := range f.DNS {
		switch {
		case d.Resolved:
			good = append(good, d.Server)
		case d.Answered:
			refused = append(refused, d.Server+" ("+orDefault(d.Code, "no address")+")")
		default:
			silent = append(silent, d.Server)
		}
	}
	switch {
	case f.SystemDNS && len(silent) == 0:
		if len(good) > 0 {
			return "success", "Names are found through " + strings.Join(good, ", ")
		}
		return "success", "Names are found"
	case f.SystemDNS && len(good) > 0:
		return "warning", "Names are found, but " + strings.Join(silent, ", ") + " did not answer"
	case f.SystemDNS:
		return "info", "Names are found, but the DNS servers did not answer a direct question from this app"
	case len(f.DNS) == 0:
		return "error", "No DNS server is set"
	case len(silent) == len(f.DNS):
		return "error", "No answer from " + strings.Join(silent, ", ")
	case len(refused) > 0 && len(good) == 0:
		return "error", "The DNS server answered but could not find the test name: " + strings.Join(refused, ", ")
	}
	return "error", "The DNS server answers, but Windows could not look up the test name"
}

func (f *troubleFacts) targetStep() (string, string) {
	t := f.Target
	if t == nil {
		return "", ""
	}
	switch {
	case t.NotFound:
		return "error", "The name " + t.Host + " was not found"
	case t.Address == "":
		return "error", "The name " + t.Host + " could not be looked up"
	}
	at := t.label()
	if !t.Literal {
		at += " (" + t.Address + ")"
	}
	switch {
	case t.reached() && t.with("open") != nil:
		return "success", fmt.Sprintf("%s accepts connections on port %d", at, t.with("open").Port)
	case t.reached():
		return "success", at + " answers"
	case t.with("closed") != nil:
		return "error", fmt.Sprintf("%s is on, but refuses connections on port %d", at, t.Port)
	case t.Ping.Received > 0:
		return "error", fmt.Sprintf("%s answers ping, but port %d does not answer", at, t.Port)
	case t.Neighbor:
		return "warning", at + " is on this network, but ignores ping and every port tested"
	case t.Traced && t.LastHop != "":
		return "error", fmt.Sprintf("%s does not answer. The last device to answer was %s, %s away", at, t.LastHop, count(t.LastHopN, "hop"))
	}
	return "error", at + " does not answer"
}

var (
	actIP      = TroubleAction{Label: "IP configuration", Page: "ipconfig"}
	actWiFi    = TroubleAction{Label: "Wi-Fi", Page: "wifi"}
	actCapture = TroubleAction{Label: "Packet capture", Page: "capture"}
)

func (a TroubleAction) says(text string) TroubleAction {
	a.Text = text
	return a
}

func try(text string) TroubleAction { return TroubleAction{Text: text} }

// troubleVerdict names the lowest layer that explains what failed. A
// destination the person asked about comes first once this computer's own
// connection is sound, or when it works although the Internet does not.
func troubleVerdict(f *troubleFacts) TroubleVerdict {
	if v := f.localVerdict(); v != nil {
		return *v
	}
	if t := f.Target; t != nil && t.reached() && !f.internet() {
		v := f.internetVerdict()
		v.Status = "warning"
		v.Title = t.label() + " can be reached, but the Internet cannot"
		return *v
	}
	if f.signInPage() && !f.DirectOK {
		// Until the sign-in is done no destination beyond this network works.
		return *f.serviceVerdict()
	}
	if t := f.Target; t != nil && !t.reached() && (t.Local || f.internet()) && (t.Address != "" || f.dnsOK()) {
		return f.targetVerdict()
	}
	if v := f.internetVerdict(); v != nil {
		return *v
	}
	if v := f.dnsVerdict(); v != nil {
		return *v
	}
	if f.Target != nil && !f.Target.reached() {
		return f.targetVerdict()
	}
	if v := f.serviceVerdict(); v != nil {
		return *v
	}
	v := TroubleVerdict{Status: "ok", Title: "No connection problem found", Cause: "The adapter, address, router, Internet, DNS and web access all work from this computer."}
	if f.TestNameBlocked {
		v.Cause = "The adapter, address, router, Internet and DNS work from this computer. Web access was not tested because DNS on this network blocks the test site."
	} else if !f.Web.Reached {
		v.Cause = "The adapter, address, router, Internet and DNS work from this computer. Web pages go through the proxy, which this check does not use."
	}
	if t := f.Target; t != nil {
		v.Title = t.label() + " can be reached"
		v.Cause = "This computer's connection works and the destination answers."
		if t.with("open") == nil && t.Port == 0 {
			v.Cause += " None of the common ports tested accepts connections, so add the port you need, such as " + t.Host + ":443, to check one service."
		}
		v.Actions = []TroubleAction{try("If a program still cannot connect, check its own address, port and sign-in settings.")}
		return v
	}
	v.Actions = []TroubleAction{try("If only one site, server or program fails, enter its address above and run this again."),
		{Text: "If the problem comes and goes, let the connection monitor run while it happens.", Label: "Connection monitor", Page: "monitor", Target: troublePing}}
	return v
}

func (f *troubleFacts) localVerdict() *TroubleVerdict {
	a := f.Adapter
	if a == nil {
		v := &TroubleVerdict{Status: "problem", Title: "This computer is not connected to a network", Cause: "No network adapter has an active link."}
		wifi, wired := false, false
		for _, d := range f.Down {
			if d.wireless() {
				wifi = true
			} else {
				wired = true
			}
		}
		if wired {
			v.Actions = append(v.Actions, try("Check that the network cable is plugged in at both ends and that the port light is on. Try another cable or port."))
		}
		if wifi {
			v.Actions = append(v.Actions, actWiFi.says("Turn Wi-Fi on, turn airplane mode off, and join your network."))
		}
		if !wifi && !wired {
			v.Actions = append(v.Actions, try("Check in Device Manager that the network adapter is present, and that it is enabled in Windows' network settings."))
		}
		v.Actions = append(v.Actions, actIP.says("Check that the adapter is not disabled."))
		return v
	}
	v4, _, self := a.usable()
	link := try("Unplug the network cable for ten seconds and plug it back in, or try another port.")
	if a.wireless() {
		link = actWiFi.says("Disconnect from Wi-Fi and join it again, and check the password.")
	}
	switch {
	case a.Duplicate && len(v4) == 0:
		return &TroubleVerdict{Status: "problem", Title: "Another device uses this computer's IP address", Cause: "Windows found the same address on another device and stopped using it on " + a.label() + ".",
			Actions: []TroubleAction{actIP.says("Switch to DHCP, or choose an address nothing else uses."), try("Find the other device and change its address.")}}
	case f.noAddress() && (self || a.DHCP):
		return &TroubleVerdict{Status: "problem", Title: "This computer did not get an IP address", Cause: "The link on " + a.label() + " is up, but no DHCP server gave it an address. The router or DHCP server may be down, or this port or Wi-Fi network may lead to the wrong network.",
			Actions: []TroubleAction{actIP.says("Renew the DHCP address."), link, try("Restart the router, or check that the DHCP server is running and has free addresses."), try("On a managed switch, check the port's VLAN and port security.")}}
	case f.noAddress():
		return &TroubleVerdict{Status: "problem", Title: "This computer has no IP address", Cause: a.label() + " is connected but has no address set.",
			Actions: []TroubleAction{actIP.says("Switch the adapter to DHCP, or enter the right address.")}}
	}
	if f.internet() || f.Gateway == "" && f.Routed {
		return nil
	}
	if f.Gateway == "" {
		return &TroubleVerdict{Status: "problem", Title: "No router (default gateway) is set", Cause: "This computer can reach its own network but has no way out of it.",
			Actions: []TroubleAction{actIP.says("Switch to DHCP, or enter the router's address as the default gateway."), try("If this network is meant to have no way out, nothing is wrong here.")}}
	}
	if !f.gatewayAnswers() {
		if ip, err := netip.ParseAddr(f.Gateway); err == nil && ip.Is4() && !a.onLink(f.Gateway) {
			return &TroubleVerdict{Status: "problem", Title: "The router address does not match this computer's address", Cause: fmt.Sprintf("The router %s is outside this computer's network %s, so it cannot be reached.", f.Gateway, v4text(v4)),
				Actions: []TroubleAction{actIP.says("Correct the IP address, subnet mask or default gateway, or switch to DHCP.")}}
		}
		// A destination on the local network that answers rules out this
		// computer's own link.
		cause := "The router " + f.Gateway + " does not answer at all. It may be off, restarting or disconnected, or this computer may be on the wrong network."
		if t := f.Target; t != nil && t.Local && t.responded() {
			cause = "Other devices on this network answer, but the router " + f.Gateway + " does not. It is probably off, restarting or disconnected."
			link = try("Check the router's power and its cable to the switch.")
		}
		return &TroubleVerdict{Status: "problem", Title: "The router does not answer", Cause: cause,
			Actions: []TroubleAction{try("Check that the router is on, then restart it."), link, actIP.says("Check that the default gateway is the right address."), try("On a managed switch, check the port's VLAN.")}}
	}
	return nil
}

func v4text(list []netip.Prefix) string {
	if len(list) == 0 {
		return ""
	}
	return list[0].Masked().String()
}

func (f *troubleFacts) internetVerdict() *TroubleVerdict {
	if f.internet() {
		return nil
	}
	if f.Proxy.Server != "" && !f.ProxyOK {
		return f.proxyVerdict()
	}
	if f.Proxy.Configured() {
		return &TroubleVerdict{Status: "warning", Title: "Direct Internet access is blocked", Cause: "This computer uses a proxy for the web, and this check connects directly. If web pages open in the browser, the network is working as its administrator set it up.",
			Actions: []TroubleAction{try("If web pages do not open either, check the proxy in Windows' proxy settings."), try("Ask the network administrator whether programs may connect without the proxy.")}}
	}
	cause := "This computer reaches the router " + f.Gateway + ", but nothing beyond it answers. The modem, the Internet provider or a firewall is the likely cause."
	if f.Gateway == "" {
		cause = "The connection is up, but nothing on the Internet answers through it. If this is a VPN, the VPN may be blocking Internet traffic."
	} else if f.InternetLastHop != "" && f.InternetLastHop != f.Gateway && f.InternetLastHopN > 1 {
		cause = fmt.Sprintf("Traffic passes the router and stops after %s, %s away. The problem is probably at the Internet provider or a firewall further along.", f.InternetLastHop, count(f.InternetLastHopN, "hop"))
	}
	actions := []TroubleAction{try("Check whether other devices on this network have Internet. If they do not, restart the modem and router."),
		try("Look for an outage at the Internet provider."), try("If only this computer is affected, check firewall rules, VPN software and security software."),
		{Text: "See where the path stops.", Label: "Trace route", Page: "trace", Target: troublePing}}
	return &TroubleVerdict{Status: "problem", Title: "The local network works, but the Internet does not", Cause: cause, Actions: actions}
}

func (f *troubleFacts) dnsVerdict() *TroubleVerdict {
	if f.dnsOK() {
		return nil
	}
	v := &TroubleVerdict{Status: "problem", Title: "The Internet works, but names cannot be looked up"}
	answered := false
	for _, d := range f.DNS {
		answered = answered || d.Answered
	}
	check := TroubleAction{Text: "Test a name against another DNS server.", Label: "DNS lookup", Page: "dns", Target: troubleName}
	switch {
	case len(f.DNS) == 0:
		v.Cause = "No DNS server is set on this computer, so names such as example.com cannot be turned into addresses."
		v.Actions = []TroubleAction{actIP.says("Get DNS servers from DHCP, or enter one.")}
	case f.PublicDNS != nil && f.PublicDNS.Resolved:
		what := "do not answer"
		if answered {
			what = "answer but cannot find Internet names"
		}
		v.Cause = "This computer's DNS servers " + what + ", while a public DNS server answers normally. The DNS servers are the problem."
		v.Actions = []TroubleAction{try("Restart the DNS server or the router that provides it."), actIP.says("Use another DNS server, or clear the DNS cache."),
			try("On a company network, ask before changing DNS: internal names need the company's servers."), check}
	case answered:
		v.Cause = "The DNS servers answer but say that well-known Internet names do not exist. This network may allow only its own names, or a DNS filter is blocking the rest."
		v.Actions = []TroubleAction{try("Ask whether this network limits DNS on purpose."), actIP.says("Check that the DNS servers are the right ones for this network."), check}
	case f.PublicDNS != nil && f.PublicDNS.Answered:
		v.Cause = "This computer's DNS servers do not answer, and a public one is reachable but refuses Internet names. A DNS filter or firewall is the likely cause."
		v.Actions = []TroubleAction{try("Check firewall, VPN and security software for DNS filtering."), actIP.says("Check the DNS servers and clear the DNS cache."), check}
	default:
		v.Cause = "Neither this computer's DNS servers nor a public one could be used. A firewall may be blocking DNS (port 53)."
		v.Actions = []TroubleAction{try("Check firewall, VPN and security software for rules that block port 53."), actIP.says("Check the DNS servers and clear the DNS cache."), check}
	}
	return v
}

func (f *troubleFacts) proxyVerdict() *TroubleVerdict {
	return &TroubleVerdict{Status: "problem", Title: "The proxy server does not answer", Cause: "Windows is set to use the proxy " + f.Proxy.Server + " for the web, but it does not accept connections, so browsers and many programs will fail.",
		Actions: []TroubleAction{try("If this network does not need a proxy, turn it off in Windows' proxy settings."), try("If it does, check the proxy's address and port with the network administrator.")}}
}

// serviceVerdict covers a connection that works but has something wrong.
func (f *troubleFacts) serviceVerdict() *TroubleVerdict {
	if f.Proxy.Server != "" && !f.ProxyOK {
		return f.proxyVerdict()
	}
	if f.signInPage() {
		return &TroubleVerdict{Status: "problem", Title: "This network wants you to sign in, or filters the web", Cause: "Another page answered in place of the test page. Guest and hotel networks do this until you sign in; some firewalls do it when they block a site.",
			Actions: []TroubleAction{try("Open a browser, go to http://neverssl.com and complete the sign-in page if one appears."), try("On a company network, ask whether a web filter blocks this computer.")}}
	}
	if !f.Web.Reached && !f.TestNameBlocked && !f.Proxy.Configured() {
		return &TroubleVerdict{Status: "problem", Title: "The Internet answers, but web pages do not load", Cause: "Names are found and the Internet answers, but the test page did not load. A firewall or security software is probably blocking web traffic.",
			Actions: []TroubleAction{try("Check firewall, VPN and security software on this computer and on the router."), {Text: "Test one website.", Label: "HTTP check", Page: "http", Target: troubleURL}, actCapture.says("Record the traffic to see what answers.")}}
	}
	if f.clockWrong() {
		return &TroubleVerdict{Status: "warning", Title: "This computer's clock is wrong", Cause: "The clock is " + skewText(f.Web.Skew) + ". Secure websites and domain sign-in reject a computer whose clock is far off.",
			Actions: []TroubleAction{try("Turn on Set time automatically in Windows' date and time settings, then select Sync now.")}}
	}
	if f.lossy() {
		v := &TroubleVerdict{Status: "warning", Title: "The connection works but loses data", Cause: fmt.Sprintf("%d of %d test packets to the Internet got no reply, while the router answered them all. The trouble is beyond the router.", f.LossInternet.Lost, f.LossInternet.Sent),
			Actions: []TroubleAction{try("Restart the modem and router. If it continues, report packet loss to the Internet provider.")}}
		if f.LossGateway.Sent == 0 || f.LossGateway.Lost == 1 {
			v.Cause = fmt.Sprintf("%d of %d test packets to the Internet got no reply.", f.LossInternet.Lost, f.LossInternet.Sent)
		} else if f.LossGateway.Lost >= 2 {
			v.Cause = fmt.Sprintf("%d of %d test packets to the router got no reply, so data is lost between this computer and the router.", f.LossGateway.Lost, f.LossGateway.Sent)
			if f.Adapter.wireless() {
				v.Actions = []TroubleAction{actWiFi.says("Move closer to the access point, or check the signal and channel."), try("Try a network cable to see whether Wi-Fi is the cause.")}
			} else {
				v.Actions = []TroubleAction{try("Try another network cable and another switch port."), try("On a managed switch, check the port for errors and a speed or duplex mismatch.")}
			}
		}
		v.Actions = append(v.Actions, TroubleAction{Text: "Watch it over a longer time.", Label: "Connection monitor", Page: "monitor", Target: troublePing})
		return v
	}
	if f.slow() {
		return &TroubleVerdict{Status: "warning", Title: "The connection works but answers slowly", Cause: fmt.Sprintf("Replies from the Internet take %.0f ms on average. That is normal on satellite and some mobile connections, and otherwise points to a busy line.", *f.LossInternet.AvgMs),
			Actions: []TroubleAction{try("Pause large downloads, uploads and backups, then run this again."), {Text: "Measure the line.", Label: "Speed test", Page: "speedtest"}}}
	}
	return nil
}

func (f *troubleFacts) targetVerdict() TroubleVerdict {
	t := f.Target
	v := TroubleVerdict{Status: "problem", Title: t.label() + " cannot be reached"}
	port := TroubleAction{Text: "Test the device's other ports.", Label: "TCP ports", Page: "tcp", Target: orDefault(t.Address, t.Host)}
	switch {
	case t.Address == "" && t.NotFound:
		v.Title = "The name " + t.Host + " does not exist"
		v.Cause = "DNS works, but it has no address for this name."
		v.Actions = []TroubleAction{try("Check the spelling."), try("For a company name, connect to the company network or VPN and run this again."), {Text: "Look the name up on another DNS server.", Label: "DNS lookup", Page: "dns", Target: t.Host}}
	case t.Address == "":
		v.Title = "The name " + t.Host + " could not be looked up"
		v.Cause = "The DNS servers did not give a usable answer for this name, though they find others."
		v.Actions = []TroubleAction{{Text: "Look the name up on another DNS server.", Label: "DNS lookup", Page: "dns", Target: t.Host}, try("Try the device's IP address instead.")}
	case t.with("closed") != nil:
		v.Title = fmt.Sprintf("%s is on, but nothing accepts connections on port %d", t.Host, t.Port)
		v.Cause = "Something at that address refused the connection. The service is stopped or uses another port, or a firewall rejects the connection."
		v.Actions = []TroubleAction{try("Check on the device that the service is running and which port it uses."), port}
	case t.Ping.Received > 0:
		v.Title = fmt.Sprintf("%s is on, but port %d does not answer", t.Host, t.Port)
		v.Cause = "The device answers ping, so the path works. A firewall on the device or along the way is probably dropping this port."
		v.Actions = []TroubleAction{try("Allow the port in the device's firewall and in any firewall between."), port}
	case t.Neighbor:
		v.Status, v.Title = "warning", t.label()+" is on this network but does not respond"
		v.Cause = "The device is switched on and connected, but it ignores ping and the ports tested. Its firewall is the likely cause."
		v.Actions = []TroubleAction{try("Check the device's firewall and that the service you need is running."), port}
	case t.Local:
		v.Cause = "It belongs to this computer's own network, but no device answers at " + t.Address + ". It is probably off, disconnected or using another address."
		v.Actions = []TroubleAction{try("Check that the device is on and connected."), {Text: "Look for it on the network; its address may have changed.", Label: "Network discovery", Page: "discover"}}
	case privateAddress(t.Address):
		v.Cause = "It is on a different private network" + f.stops(t) + ". A VPN that is not connected, a missing route or a firewall between the networks is the likely cause."
		v.Actions = []TroubleAction{try("Connect the VPN if this network needs one."), try("Check the route to that network and the firewall between."), {Text: "Check this computer's routes.", Label: "Routing table", Page: "routes"}, {Text: "See where the path stops.", Label: "Trace route", Page: "trace", Target: t.Address}}
	default:
		v.Cause = "The Internet works from here, but this destination does not answer" + f.stops(t) + ". It may be down, or it may block this network."
		v.Actions = []TroubleAction{try("Try it from another network, such as a phone with Wi-Fi off. If it fails there too, the destination is down."), {Text: "See where the path stops.", Label: "Trace route", Page: "trace", Target: t.Address}}
	}
	return v
}

func (f *troubleFacts) stops(t *troubleTarget) string {
	if t.LastHop == "" {
		return ""
	}
	if t.LastHop == f.Gateway {
		return ", and nothing past the router " + t.LastHop + " answers"
	}
	return ", and nothing past " + t.LastHop + " answers"
}

func privateAddress(address string) bool {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}
