package editor

import (
	ui "networktoolkit/internal/nativeui"
)

// blankView is the editor with no document, as the page shows it: an empty
// text area with line 1 in the gutter. Typing or pasting starts Untitled.txt
// with that text (the page's input on an empty editor makes a new file).
type blankView struct {
	ui.Node
	e       *Editor
	pending *Document // the new document typing goes to while it opens
	typed   string    // what was typed before it opened
}

func newBlankView(e *Editor) *blankView {
	b := &blankView{e: e}
	b.Grow, b.Shrink = 1, true
	b.Focusable, b.Cursor, b.Label = true, ui.CursorText, "Editable file contents"
	return b
}

func (b *blankView) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 200, H: 120} }
func (b *blankView) Layout(_ *ui.Ctx, r ui.Rect)      { b.Bounds = r }

func (b *blankView) Paint(x *ui.Ctx, c ui.Canvas) {
	v, t, r := b.e.view, x.Theme, b.Bounds
	pal := codeColors{bg: t.Input, fg: t.Text}
	if v.Colors != nil {
		pal = v.Colors(t)
	}
	c.FillRect(r, pal.bg)
	g := v.gutter(x)
	c.FillRect(ui.Rect{X: r.X + g - 1, Y: r.Y, W: 1, H: r.H}, t.Border)
	f, lh := v.font(x), v.lineH()
	y := r.Y + padTop
	w := c.MeasureText(f, "1").W
	c.Text(f, t.Faint, r.X+g-1-gutterPadR-w, y+(lh-ui.LineHeight(f))/2, "1")
	if x.Focused(b) {
		c.FillRect(ui.Rect{X: r.X + g + padLeft, Y: y, W: 1, H: lh}, pal.fg)
	}
}

func (b *blankView) Event(x *ui.Ctx, ev *ui.Event) bool {
	switch ev.Kind {
	case ui.MouseDown:
		x.Focus(b)
		x.Invalidate()
		return true
	case ui.FocusIn, ui.FocusOut:
		x.Invalidate()
		return true
	case ui.Char:
		if ev.Ctrl() && !ev.Alt() || ev.Rune < 0x20 || ev.Rune == 0x7f {
			return false
		}
		b.start(x, string(ev.Rune))
		return true
	case ui.KeyDown:
		switch {
		case ev.Key == ui.KeyEnter && ev.Mods == 0:
			b.start(x, "\n")
			return true
		case ev.Key == ui.KeyTab && ev.Mods == 0:
			b.start(x, "\t")
			return true
		case ev.Ctrl() && !ev.Alt() && ev.Key == 'V' || ev.Shift() && ev.Key == ui.KeyInsert:
			if x.Host != nil {
				if s, ok := x.Host.ClipboardText(); ok && s != "" {
					b.start(x, s)
				}
			}
			return true
		}
	}
	return false
}

// start makes Untitled.txt and types text into it once it is open; keys
// pressed while it opens follow in order.
func (b *blankView) start(x *ui.Ctx, text string) {
	if b.pending != nil {
		b.typed += text
		return
	}
	e := b.e
	e.New()
	d := e.active
	if d == nil {
		return
	}
	b.pending, b.typed = d, text
	d.whenOpen(func() {
		s := b.typed
		b.pending, b.typed = nil, ""
		if e.active != d || e.x == nil {
			return
		}
		e.view.focus(e.x)
		e.view.Insert(e.x, s)
	})
}
