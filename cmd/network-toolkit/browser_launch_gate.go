package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// browserLaunchGate protects the HTML documents that carry the session token
// when the interface runs in an ordinary browser window (the Linux edition).
// The launch URL is public. A one-time code reaches the operator separately
// from the browser command line. Exchange it only in a same-origin POST.
type browserLaunchGate struct {
	mu      sync.Mutex
	cookie  string
	tickets map[string]time.Time
	now     func() time.Time
}

const (
	browserLaunchCookie   = "ntk_window"
	browserLaunchPath     = "/launch"
	browserLaunchLifetime = 2 * time.Minute
	browserLaunchMaxOpen  = 8
)

func newBrowserLaunchGate() *browserLaunchGate {
	return &browserLaunchGate{cookie: randomHex(32), tickets: map[string]time.Time{}, now: time.Now}
}

// Ticket returns a short-lived window pairing code. Do not log it.
func (g *browserLaunchGate) Ticket() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for t, expires := range g.tickets {
		if !now.Before(expires) {
			delete(g.tickets, t)
		}
	}
	for len(g.tickets) >= browserLaunchMaxOpen {
		oldest, when := "", time.Time{}
		for t, expires := range g.tickets {
			if oldest == "" || expires.Before(when) {
				oldest, when = t, expires
			}
		}
		delete(g.tickets, oldest)
	}
	ticket := randomHex(8)
	g.tickets[ticket] = now.Add(browserLaunchLifetime)
	return ticket
}

func (g *browserLaunchGate) consume(ticket string) bool {
	if len(ticket) != 16 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for t, expires := range g.tickets {
		if subtle.ConstantTimeCompare([]byte(t), []byte(ticket)) == 1 {
			delete(g.tickets, t)
			return g.now().Before(expires)
		}
	}
	return false
}

// Allowed reports whether the request comes from a window opened by this app.
func (g *browserLaunchGate) Allowed(r *http.Request) bool {
	if g == nil {
		return true
	}
	c, err := r.Cookie(browserLaunchCookie)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(g.cookie)) == 1
}

// HandleLaunch serves /launch. It reports whether the request was handled.
func (g *browserLaunchGate) HandleLaunch(w http.ResponseWriter, r *http.Request) bool {
	if g == nil || r.URL.Path != browserLaunchPath {
		return false
	}
	if r.Method == http.MethodGet && r.URL.RawQuery == "" {
		if g.Allowed(r) {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return true
		}
		// no-referrer makes browsers send Origin: null on a form POST.
		// Keep the exact origin for this same-origin form only. Its URL
		// is public and cross-origin requests still get no referrer.
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Open Network Toolkit</title>
<style>body{font:17px system-ui;max-width:28rem;margin:12vh auto;padding:2rem;color:#132b40}input,button{padding:.75rem;font:inherit;border:1px solid #8597a4;border-radius:6px}button{background:#075e74;color:white}</style>
<h1>Open Network Toolkit</h1><p>Enter the one-time code shown by Network Toolkit on this computer. The code expires in two minutes.</p>
<form method="post" action="/launch"><label for="code">Window code</label><p><input id="code" type="text" name="code" autofocus maxlength="16" autocomplete="off" required> <button>Open</button></p></form></html>`))
		return true
	}
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Origin") != "http://"+r.Host {
		writeBrowserLaunchRefusal(w, "Open the window from Network Toolkit.")
		return true
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256)
	if r.ParseForm() != nil || !g.consume(strings.ToLower(strings.TrimSpace(r.PostForm.Get("code")))) {
		writeBrowserLaunchRefusal(w, "This code is invalid or expired. Go back and try again, or restart Network Toolkit for a new code.")
		return true
	}
	http.SetCookie(w, &http.Cookie{Name: browserLaunchCookie, Value: g.cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return true
}

// Refuse writes the page shown to a request without the window cookie.
func (g *browserLaunchGate) Refuse(w http.ResponseWriter) {
	writeBrowserLaunchRefusal(w, "This page opens only in the window that Network Toolkit started.")
}

func writeBrowserLaunchRefusal(w http.ResponseWriter, reason string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>Network Toolkit</title><body style="font:15px system-ui,sans-serif;margin:3rem;max-width:40rem;color:#1f2937"><h1 style="font-size:1.3rem">Open Network Toolkit from its launcher</h1><p>` + reason + `</p><p>Start Network Toolkit again (or choose it in your applications menu) and it opens its own window.</p></body>`))
}

// appUIHostOverride records how a Linux window was actually opened
// ("linux-window" or "browser-tab"); the status API reports it so the page
// can offer Quit Network Toolkit where a browser tab cannot close the app.
var appUIHostOverride atomic.Pointer[string]

func setAppUIHost(host string) { appUIHostOverride.Store(&host) }

func (a *application) currentUIHost() string {
	if host := appUIHostOverride.Load(); host != nil {
		return *host
	}
	return a.uiHost
}

// lastPageRequest is the time of the latest authorized API request from a
// page. The Linux window launcher uses it to tell a closed window from one
// the browser handed to another of its processes.
var lastPageRequest atomic.Int64
