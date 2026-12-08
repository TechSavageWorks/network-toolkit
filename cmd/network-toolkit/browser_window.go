package main

import (
	"context"
	"strings"
	"time"
)

// A browser window shows the interface in the Linux edition. The page is
// opened through a one-time launch link (browserLaunchGate), so only that
// window receives the token. Windows always opens the native interface
// (internal/nativeui); Classic and its Edge/Chrome fallback are gone (owner,
// 2026-12-08).

// appLaunchGate is set by main when the interface opens in a browser window.
var appLaunchGate *browserLaunchGate

func setAppLaunchGate(g *browserLaunchGate) { appLaunchGate = g }

// appLaunchURL turns the app's address into a fresh one-time launch link.
func appLaunchURL(base string) string {
	if appLaunchGate == nil {
		return base
	}
	return strings.TrimSuffix(base, "/") + appLaunchGate.Ticket()
}

// The page polls the engine about every 2 seconds while open. After the
// window process exits, a page that is still polling lives in another browser
// process; a closed window goes quiet.
const pageQuietAfterExit = 8 * time.Second

func pageStillOpen(ctx context.Context, exited time.Time, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
	}
	return time.Unix(0, lastPageRequest.Load()).After(exited.Add(wait / 4))
}

// appBrowserArgs opens the local interface in its own Chromium-family profile.
// The suppression switches are documented by GoogleChrome/chrome-launcher in
// docs/chrome-flags-for-tools.md. They leave browser security, explicit file
// dialogs, clipboard permission and unsaved-work close protection enabled.
// Do not use headless-only popup switches or blanket permission denial here.
func appBrowserArgs(url, profile string) []string {
	return []string{
		"--app=" + url,
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-extensions",
		"--disable-component-extensions-with-background-pages",
		"--disable-default-apps",
		"--disable-background-mode",
		"--disable-notifications",
		"--disable-features=Translate",
		"--window-size=1280,860",
	}
}
