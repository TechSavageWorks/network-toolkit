//go:build windows

package main

import (
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"networktoolkit/internal/desktop"
	"networktoolkit/internal/model"
	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/editor"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/win32"
)

// nativeWindowChosen reports NETWORK_TOOLKIT_WINDOW=native: the main window
// or the standalone Text Editor opens the native interface (no WebView2, no
// browser); the web interface stays the fallback.
func nativeWindowChosen(title string) bool {
	return windowModeChoice() == "native" && (title == appName || title == standaloneEditorTitle || title == appName+" Terminal")
}

// nativeViewChosen reports that a detached Terminal or Text Editor window
// opens natively (the owner engine runs the native interface, and its child
// inherits NETWORK_TOOLKIT_WINDOW).
func nativeViewChosen() bool { return windowModeChoice() == "native" }

type nativeWindowSpec struct {
	title         string
	icon          int
	width, height float64
	minW, minH    float64
	// activate raises the window when the owner engine says so (detached
	// windows; watchWindowActivation feeds it).
	activate <-chan struct{}
	// dataDir keeps the window's size and place (Network_Toolkit.window.json,
	// shared with the WebView2 window of the same folder); "" keeps none.
	dataDir string
	onReady func()
}

// runNativeWindow runs the native main window until it closes. It talks to
// this engine over the same routes and token as the page.
func runNativeWindow(ctx context.Context, url, sessionToken, dataDir, title string, stop context.CancelFunc, onReady func()) error {
	loadNativeIcons()
	if title == appName+" Terminal" {
		// The standalone Terminal (`--terminal`, Network_Toolkit_Terminal.exe):
		// the Terminal page alone, over this engine's session token.
		shell := app.NewStandaloneShell(engine.New(url, sessionToken), model.Version, "terminal")
		return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
			title: title, icon: desktop.IconTerminal, width: 1024, height: 700, minW: 640, minH: 400, dataDir: dataDir, onReady: onReady,
		})
	}
	if title == standaloneEditorTitle {
		// The standalone Text Editor: the editor alone, at the detached
		// editor window's minimum size.
		shell := app.NewAppShell(engine.New(url, sessionToken), model.Version, app.AppEditor)
		return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
			title: title, icon: desktop.IconEditor, width: 1280, height: 800, minW: 640, minH: 400, dataDir: dataDir, onReady: onReady,
		})
	}
	shell := app.NewShell(engine.New(url, sessionToken), model.Version)
	return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
		title: appName, icon: desktop.IconToolkit, width: 1280, height: 800, minW: 960, minH: 600, dataDir: dataDir, onReady: onReady,
	})
}

// runNativeView runs a detached window (kind app.ViewTerminal or
// app.ViewEditor) against the owner engine at ownerHost with the view token:
// the owner allows that token only the view's own routes.
func runNativeView(ctx context.Context, kind, ownerHost, viewID, viewToken, dataDir, title string, activate <-chan struct{}, stop context.CancelFunc) error {
	loadNativeIcons()
	url := "http://" + ownerHost
	shell := app.NewViewShell(engine.New(url, viewToken), model.Version, app.ViewInfo{Kind: kind, ID: viewID, Title: title})
	icon := desktop.IconTerminal
	if kind == app.ViewEditor {
		icon = desktop.IconEditor
	}
	return runNativeShell(ctx, url, viewToken, stop, shell, nativeWindowSpec{
		title: title, icon: icon, width: 1024, height: 700, minW: 640, minH: 400, activate: activate, dataDir: dataDir,
	})
}

func loadNativeIcons() {
	if index, err := web.ReadFile("web/index.html"); err == nil {
		_ = nativeui.LoadIcons(index)
	}
	win32.EnableDPIAwareness()
}

func runNativeShell(ctx context.Context, url, token string, stop context.CancelFunc, shell *app.Shell, spec nativeWindowSpec) error {
	windowCtx, endWindow := context.WithCancel(ctx)
	defer endWindow()
	var window *win32.Window
	var state *appstate.Store
	// The saved theme and accent (shared with the other apps of the data
	// folder) apply at start and whenever they change; the sidebar's theme
	// button saves the other theme.
	applyTheme := func() {
		if window == nil || state == nil {
			return
		}
		t := appstate.Theme(state)
		window.UI.SetTheme(t)
		window.SetDark(t.Name != "light")
	}
	// Interface size (the shared uiScale key, Automatic by the monitor's work
	// area as the WebView2 window does) applies at start, when it changes
	// and when the window moves to another monitor.
	applyZoom := func() {
		if window == nil || state == nil {
			return
		}
		w, h := window.WorkArea()
		window.SetZoom(desktop.UIZoom(os.Getenv(desktop.UIScaleEnvironment), state.String("uiScale", "auto"), w, h))
	}
	shell.OnTheme = func() {
		if state == nil {
			return
		}
		next := "light"
		if appstate.ThemeName(state) == "light" {
			next = "dark"
		}
		_ = state.Set("theme", next)
		applyTheme()
	}
	// forced skips BeforeClose: a page already asked (Shell.ForceClose).
	// finished: the owner ended the view, or the engine agreed to stop (or
	// is stopping), so the window just closes.
	forced, finished := false, false
	shell.OnQuit = func() {
		if window != nil {
			window.Close()
		}
	}
	shell.ForceClose = func() {
		forced = true
		if window != nil {
			window.Close()
		}
	}
	primaryClose := &nativePrimaryClose{
		flush: func(done func(error)) {
			if state == nil || !state.Loaded() {
				done(nil)
				return
			}
			state.Flush(done)
		},
		shutdown: func(done func(error)) {
			go func() {
				shutdownCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				err := shell.Engine.Post(shutdownCtx, "/api/shutdown", map[string]any{}, nil)
				cancel()
				shell.Post(func() { done(err) })
			}()
		},
		notify: func(message string) {
			forced = false
			shell.Toast(message, "error")
		},
		closed: func() {
			finished = true
			if window != nil {
				window.Close()
			}
		},
	}
	if shell.View() == nil && shell.App() == "" && shell.Standalone() == "" {
		shell.OnInterfaceRestart = func(mode string, closeActivities bool) {
			if !validInterfaceMode(mode) {
				return
			}
			// The settings action has saved any restorable editor session and
			// checked for unsaved work. The normal host close sequence now
			// flushes preferences and lets the engine prepare the replacement.
			primaryClose.requestWith(func(done func(error)) {
				go func() {
					restartCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
					defer cancel()
					err := shell.Engine.Post(restartCtx, "/api/shutdown?interface="+mode, map[string]any{"closeActivities": closeActivities}, nil)
					shell.Post(func() { done(err) })
				}()
			}, true)
		}
	}
	// The window opens where it was last closed (as the WebView2 window
	// does) and saves its place whenever the user moves, resizes, maximizes
	// or restores it, so a restart, an update or a crash keeps it.
	var placement win32.Placement
	if r, maximized, ok := desktop.LoadWindowPlacement(spec.dataDir, int32(spec.minW), int32(spec.minH)); ok {
		placement = win32.Placement{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom, Maximized: maximized}
	}
	return win32.Run(win32.Options{
		Title: spec.title, Width: spec.width, Height: spec.height, MinWidth: spec.minW, MinHeight: spec.minH,
		Dark: true, IconResource: spec.icon, Placement: placement,
		OnFocus: func() {
			if shell.OnWindowFocus != nil {
				shell.OnWindowFocus()
			}
		},
		OnPlacement: func(p win32.Placement) {
			_ = desktop.SaveWindowPlacement(spec.dataDir, desktop.Rect{Left: p.Left, Top: p.Top, Right: p.Right, Bottom: p.Bottom}, p.Maximized)
		},
		OnClose: func() bool {
			if finished || ctx.Err() != nil {
				stop()
				return true
			}
			if !forced && !shell.CanClose() {
				return false
			}
			if shell.View() != nil {
				stop()
				return true
			}
			// The main window and the standalone apps stop the engine as
			// the page's closeApp() does (native_close.go).
			primaryClose.request()
			return false
		},
		Ready: func(w *win32.Window) {
			window = w
			shell.SetPost(w.Post)
			if shell.View() == nil && shell.App() == "" && shell.Standalone() == "" {
				editor.StartRemoteEdits(windowCtx, shell, func() bool {
					for _, overlay := range w.UI.Overlays() {
						if overlay.Modal {
							return true
						}
					}
					return false
				})
			}
			w.UI.Shortcut = shell.Shortcut
			// Ctrl+wheel over anything that does not zoom its own text
			// changes the Interface size one choice per notch and saves
			// it, as Ctrl+wheel zoomed the WebView2 window (owner request
			// on 1.21.126). A touchpad's small steps add up to one notch.
			var ctrlWheel float64
			w.UI.CtrlWheel = func(_ *nativeui.Ctx, e *nativeui.Event) {
				if state == nil || os.Getenv(desktop.UIScaleEnvironment) != "" {
					return
				}
				if (ctrlWheel > 0) != (e.Wheel > 0) {
					ctrlWheel = 0
				}
				ctrlWheel += e.Wheel
				if math.Abs(ctrlWheel) < 1 {
					return
				}
				up := ctrlWheel > 0
				ctrlWheel = 0
				next := desktop.StepUIScaleChoice(window.Zoom(), up)
				if next != state.String("uiScale", "auto") {
					_ = state.Set("uiScale", next)
					applyZoom()
				}
			}
			state = appstate.Of(shell.Engine, shell.Post).State
			state.Subscribe("theme", applyTheme)
			state.Subscribe("accentColor", applyTheme)
			state.Subscribe("diagnosticColors", applyTheme)
			state.Subscribe("uiScale", applyZoom)
			if state.Loaded() {
				applyTheme()
				applyZoom()
			}
			go func() {
				tick := time.NewTicker(2 * time.Second)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						w.Post(applyZoom)
					}
				}
			}()
			if port := enginePort(url); port > 0 {
				// Only editor windows (the main window holds one) take
				// a tab dropped with Alt.
				switch v := shell.View(); {
				case v == nil:
					w.SetTag(port, "")
				case v.Kind == app.ViewEditor:
					w.SetTag(port, v.ID)
				}
				shell.EnginePort = port
				shell.WindowAt = w.TagAt
			}
			shell.SetExplorerDrag(func() (string, error) {
				outcome, err := desktop.RunExplorerDrag(ctx, w.HWND(), url, token, w.ReleasePointer)
				if outcome != "" {
					w.EndPointer()
				}
				return outcome, err
			})
			if spec.activate != nil {
				go func() {
					for {
						select {
						case <-ctx.Done():
							return
						case <-spec.activate:
							w.Post(w.Raise)
						}
					}
				}()
			}
			go func() { <-ctx.Done(); w.Post(func() { finished = true; w.Close() }) }()
			if spec.onReady != nil && ctx.Err() == nil {
				spec.onReady()
			}
		},
	}, nativeui.ThemeNamed("dark"), shell)
}

// enginePort is the port of the engine at url ("http://127.0.0.1:port").
func enginePort(url string) int {
	i := strings.LastIndexByte(url, ':')
	if i < 0 {
		return 0
	}
	port, err := strconv.Atoi(strings.TrimRight(url[i+1:], "/"))
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	return port
}
