package editor

import (
	"fmt"
	"strings"

	"networktoolkit/internal/nativeui/app"
)

// Closing the window (prepareWindowClose of file-editor.js) and installing
// an update (editorInstallBlockReason of app-updater.js).

// hookShell connects the editor to its window's close and the updater.
func (e *Editor) hookShell(sh *app.Shell) {
	sh.InstallBlockers = append(sh.InstallBlockers, e.installBlock)
	sh.InstallPrepare = append(sh.InstallPrepare, e.installPrepare)
	sh.InstallReview = append(sh.InstallReview, func() ([]string, int) { return e.installReview(false) })
	sh.BeforeClose = append(sh.BeforeClose, func() bool {
		return e.beforeClose(func() { sh.Show("editor") }, func() {
			if sh.ForceClose != nil {
				sh.ForceClose()
			}
		})
	})
}

func (e *Editor) installBlock() string {
	if e.handoverBusy() {
		return "Wait for the Text Editor document hand-over to finish before installing."
	}
	if e.closing {
		return "The Text Editor is closing. Wait for it to finish, then install; installation was not started."
	}
	lost, _ := e.installReview(true)
	if len(lost) == 0 {
		return ""
	}
	msg := "Save or close these Text Editor documents before installing: " + strings.Join(lost, ", ") + "."
	if !e.sessionKeeping() && sessionOf(e) != nil {
		msg += " Or turn on Reopen files and unsaved changes (Text Editor → More), which keeps unsaved text across the restart."
	}
	return msg + " Installation was not started."
}

// sessionKeeping reports whether this editor keeps its documents for next
// time (a primary window whose session is ready and turned on).
func (e *Editor) sessionKeeping() bool {
	s := sessionOf(e)
	return s != nil && s.phase == "ready" && s.enabled()
}

// installReview lists the documents an update restart would lose, and counts
// those that reopen afterwards. Saved documents lose nothing. With exact, a
// document with unsaved text counts as kept only when the session holds it
// as it is now (after installPrepare); otherwise keeping is enough.
func (e *Editor) installReview(exact bool) (lost []string, kept int) {
	keeping := e.sessionKeeping()
	for _, d := range e.docs {
		name := sessionName(d)
		switch {
		case d.Loading:
			lost = append(lost, name+" (still opening)")
		case d.locked || d.Busy():
			lost = append(lost, name+" (still saving or replacing)")
		case keeping && (!exact || e.SessionKept(d)):
			kept++
		case d.saveFailed:
			lost = append(lost, name+" (last save failed)")
		case d.Dirty():
			lost = append(lost, name+" (unsaved changes)")
		}
	}
	return lost, kept
}

// installPrepare keeps the session as it is now before an update installs.
func (e *Editor) installPrepare(done func()) {
	s := sessionOf(e)
	if s == nil || !e.sessionKeeping() {
		done()
		return
	}
	s.save(true, func(error) { done() })
}

// beforeClose reports whether the window may close now. Otherwise it asks
// (show brings the editor forward first) and calls force once the user
// chose to discard.
func (e *Editor) beforeClose(show, force func()) bool {
	if e.handoverBusy() {
		e.setMessage("Wait for the document hand-over to finish before closing this window.", true)
		show()
		return false
	}
	if e.closing {
		return true
	}
	for _, d := range e.docs {
		if d.Loading || d.locked || d.Busy() || d.frozen || e.handoverBusy() {
			e.setMessage("Finish pending editor operations before closing this window.", true)
			show()
			return false
		}
	}
	kept := map[*Document]bool{}
	if e.keepForClose != nil {
		kept = e.keepForClose()
	}
	dirty, failed := 0, false
	for _, d := range e.docs {
		if kept[d] {
			continue
		}
		if d.Dirty() {
			dirty++
		}
		failed = failed || d.saveFailed
	}
	if !failed && !(e.askOnClose && dirty > 0) {
		return true
	}
	msg := fmt.Sprintf("Discard unsaved changes in %d file(s) when this window closes?", dirty)
	if failed {
		msg = "A previous save failed. " + msg
	}
	show()
	e.ask(askOptions{title: "Close editor window", message: msg, accept: "Discard and close"}, func(string) {
		e.closing = true
		force()
	})
	return false
}
