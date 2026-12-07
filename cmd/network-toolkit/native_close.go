package main

// nativePrimaryClose is the native main window's half of closeApp() in
// web/index.html: once the pages agreed to close (Shell.CanClose), the
// settings are saved and the engine is told with POST /api/shutdown, which
// approves the editor close (beginHomeClose, approveHomeClose) and stops the
// app. Destroying the window without it left every editor document owned by
// the closed window: the engine kept them as recovered documents and opened
// the window again at once, so the app could never be closed (owner report on
// v1.21.117 and later: "closing ... just flashes the screen and causes it to
// reposition"), and a change of Interface never took effect.
//
// Every callback runs on the window thread.
type nativePrimaryClose struct {
	flush    func(done func(error)) // save the settings (appstate Store.Flush)
	shutdown func(done func(error)) // POST /api/shutdown off the window thread
	notify   func(message string)   // tell the user why the window stays open
	closed   func()                 // close the window without asking again
	running  bool
	// unsaved is set after a save failed and the user was told: the next
	// close closes without the save, as the page's "Close anyway".
	unsaved bool
}

// request starts the close; the window stays open until shutdown succeeds.
func (c *nativePrimaryClose) request() {
	c.requestWith(c.shutdown, false)
}

func (c *nativePrimaryClose) requestWith(shutdown func(func(error)), switching bool) {
	if c.running {
		return
	}
	c.running = true
	stopApp := func() {
		shutdown(func(err error) {
			c.running = false
			if err != nil {
				if switching {
					c.notify("Network Toolkit could not switch interfaces: " + err.Error())
				} else {
					c.notify("Network Toolkit could not close: " + err.Error())
				}
				return
			}
			c.closed()
		})
	}
	if c.unsaved && !switching {
		stopApp()
		return
	}
	c.flush(func(err error) {
		if err != nil {
			c.running = false
			if switching {
				c.notify("Settings could not be saved. Network Toolkit did not restart: " + err.Error())
				return
			}
			c.unsaved = true
			c.notify("Your last changes were not saved: " + err.Error() + " Close the window again to close anyway and lose those changes.")
			return
		}
		c.unsaved = false
		stopApp()
	})
}
