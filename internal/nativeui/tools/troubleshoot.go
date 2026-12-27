package tools

import (
	"encoding/json"
	"strings"

	"networktoolkit/internal/diag"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
)

// Troubleshoot (Diagnose): one button that checks this computer's connection
// layer by layer, and optionally one destination, and names the likely cause.
// The engine runs it as an ordinary diagnostic job (internal/diag,
// troubleshoot), so it can be stopped and appears in Reports; the page only
// shows the steps as they settle and the conclusion.

const troubleTool = "troubleshoot"

func init() {
	app.Register(troubleTool, app.Page{
		Eyebrow:     "Diagnose",
		Title:       "Troubleshoot",
		Description: "Find out why a connection does not work, and what to try. The checks change nothing on this computer.",
		Diagnostic:  true,
		Build:       func(s *app.Shell) ui.Widget { return newTroublePage(envOf(s)) },
		Leave: func(s *app.Shell) {
			if p := troublePages[s]; p != nil {
				p.unwatch()
			}
		},
	})
	detailHooks[troubleTool] = func(e *env, j *appstate.Job) ui.Widget {
		return troubleView(e, readTrouble(j), nil)
	}
}

var troublePages = map[*app.Shell]*troublePage{}

type troublePage struct {
	ui.Box
	e           *env
	target      *ui.TextField
	busy        bool
	watched     string
	stopWatch   func()
	fingerprint string
}

func newTroublePage(e *env) ui.Widget {
	p := &troublePage{e: e}
	troublePages[e.shell] = p
	p.Axis, p.Align = ui.AxisColumn, ui.AlignStretch
	p.target = ui.NewTextField("Optional, such as example.com or 192.0.2.10:443", nil)
	p.target.Label = "Site, server or device that does not work"
	p.target.Mono, p.target.Clear, p.target.Height = true, true, 40
	p.target.OnEnter = p.start
	e.app.Jobs.Subscribe(func() { p.paint(false) })
	r := pageRoot(p)
	r.onLayout = func(*ui.Ctx) { p.watch() }
	p.paint(true)
	return pageScroll(r)
}

func (p *troublePage) job() *appstate.Job {
	if j := p.e.app.Jobs.Get(selectedJob[troubleTool]); j != nil {
		return j
	}
	return p.e.app.Jobs.Latest(troubleTool)
}

func (p *troublePage) trouble() *troubleRun { return readTrouble(p.job()) }

func (p *troublePage) unwatch() {
	if p.stopWatch != nil {
		p.stopWatch()
	}
	p.stopWatch, p.watched = nil, ""
}

// watch keeps the shown run's full record (its steps) fresh.
func (p *troublePage) watch() {
	j := p.job()
	if p.e.shell.Active != troubleTool || j == nil {
		p.unwatch()
		return
	}
	if p.watched != j.ID {
		p.unwatch()
		p.watched, p.stopWatch = j.ID, p.e.app.Jobs.Watch(j.ID)
	}
}

// troubleTargetText accepts what people paste: an address of a web page
// becomes its host and port, so no path or sign-in details are sent or kept.
func troubleTargetText(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	if strings.Contains(v, "://") {
		en, ok := endpointFromURL(v)
		if !ok {
			return "", false
		}
		return hostPort(en.Host, en.Port), true
	}
	en, ok := parseEntryEndpoint(v)
	if !ok {
		return "", false
	}
	return hostPort(en.Host, en.Port), true
}

func hostPort(host string, port int) string {
	if port == 0 {
		return host
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + itoa(port)
}

func (p *troublePage) start() {
	e := p.e
	if !e.app.Jobs.Online() {
		e.toast("Open the portable executable to run live diagnostics.", "error")
		return
	}
	if p.busy || p.job().Running() {
		return
	}
	target, ok := troubleTargetText(p.target.Value)
	if !ok {
		e.toast("Enter one website, computer name or IP address, with an optional port, or leave the field empty.", "error")
		if lastCtx != nil {
			lastCtx.Focus(p.target)
		}
		return
	}
	p.target.SetValue(target)
	p.busy = true
	p.paint(true)
	e.app.Jobs.Create(troubleTool, target, map[string]any{}, func(j *appstate.Job, err error) {
		p.busy = false
		if err != nil {
			e.toast(err.Error(), "error")
		} else {
			selectedJob[troubleTool] = j.ID
		}
		p.paint(true)
	})
}

func (p *troublePage) paint(force bool) {
	j := p.job()
	t := p.trouble()
	key, _ := json.Marshal([]any{t, p.busy, p.e.app.Jobs.Online()})
	if !force && string(key) == p.fingerprint {
		return
	}
	p.fingerprint = string(key)
	running := p.busy || t != nil && t.Running
	p.target.Disabled = running
	run := ui.NewButton("Start troubleshooting", "play", ui.BtnPrimary, p.start)
	run.Disabled = !p.e.app.Jobs.Online()
	if t != nil && !running {
		run.Text = "Run again"
	}
	if running {
		run = ui.NewButton("Stop", "stop", ui.BtnDanger, func() {
			if j := p.job(); j.Running() {
				p.e.cancelJob(j.ID)
			}
		})
		run.Disabled = p.busy
	}
	field := ui.VBox(6, fieldLabel("Site, server or device that does not work (optional)", 11), p.target)
	field.Align, field.Grow, field.Shrink = ui.AlignStretch, 1, true
	row := ui.HBox(12, field, run)
	row.Align = ui.AlignEnd
	form := card(ui.Sym(16, 18), row, marginTop(helpLine("Leave it empty to check this computer's own connection. The checks contact your router, your DNS servers, Cloudflare (1.1.1.1), Google (8.8.8.8) and Microsoft's connection test page."), 10))
	form.Align = ui.AlignStretch
	p.Children = []ui.Widget{form}
	if t != nil {
		p.Children = append(p.Children, marginTop(troubleView(p.e, t, j), 16))
	} else if !p.busy {
		p.Children = append(p.Children, marginTop(emptyState("wrench", "Something not connecting?", "Select Start troubleshooting. It takes about 15 seconds.", false), 24))
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// troubleRun is one run as the page shows it.
type troubleRun struct {
	Target, Status, Error, Started string
	Running                        bool
	Steps                          []diag.TroubleStep
	Verdict                        *diag.TroubleVerdict
}

// readTrouble takes the finished result, or the live events of a run in
// progress, where a later event replaces the step's earlier one.
func readTrouble(j *appstate.Job) *troubleRun {
	if j == nil {
		return nil
	}
	t := &troubleRun{Target: j.Target, Status: j.Status, Error: j.Error, Started: j.Started, Running: j.Running()}
	var data struct {
		Steps   []diag.TroubleStep   `json:"steps"`
		Verdict *diag.TroubleVerdict `json:"verdict"`
	}
	if raw := resultData(j); len(raw) > 0 && json.Unmarshal(raw, &data) == nil && len(data.Steps) > 0 {
		t.Steps, t.Verdict = data.Steps, data.Verdict
		return t
	}
	at := map[string]int{}
	for _, ev := range j.Events {
		var item struct {
			Type  string           `json:"type"`
			Value diag.TroubleStep `json:"value"`
		}
		if json.Unmarshal(ev.Data, &item) != nil || item.Type != "step" || item.Value.ID == "" {
			continue
		}
		if i, ok := at[item.Value.ID]; ok {
			t.Steps[i] = item.Value
			continue
		}
		at[item.Value.ID] = len(t.Steps)
		t.Steps = append(t.Steps, item.Value)
	}
	return t
}

// troubleView is the conclusion and the checks; j is nil outside the page,
// where the Reports dialog has its own Copy and Export and opens no tools.
func troubleView(e *env, t *troubleRun, j *appstate.Job) ui.Widget {
	out := ui.VBox(16)
	out.Align = ui.AlignStretch
	switch {
	case t.Verdict != nil:
		out.Children = append(out.Children, troubleVerdictCard(e, t.Verdict, j != nil))
	case t.Running:
		out.Children = append(out.Children, notice("info", "refresh", "", "Checking the connection. The result appears here in about 15 seconds."))
	case t.Error != "":
		out.Children = append(out.Children, notice("bad", "alert", "", t.Error))
	case t.Status == "cancelled":
		out.Children = append(out.Children, notice("", "info", "", "Stopped before the checks finished."))
	}
	if len(t.Steps) == 0 {
		return out
	}
	rows := ui.VBox(0)
	rows.Align = ui.AlignStretch
	for i, s := range t.Steps {
		if s.Status == "running" && !t.Running {
			s.Status, s.Detail = "skipped", "Not finished"
		}
		rows.Children = append(rows.Children, troubleRow(s, i == len(t.Steps)-1))
	}
	var actions []ui.Widget
	if j != nil && !t.Running {
		cp := ui.NewButton("Copy result", "copy", ui.BtnDefault, func() { e.copyResultsSnapshot(troubleSnapshot(t)) })
		ex := ui.NewButton("Export", "download", ui.BtnDefault, func() { e.showResultsExport(troubleSnapshot(t)) })
		cp.Small, ex.Small = true, true
		actions = []ui.Widget{cp, ex}
	}
	sub := "This computer's connection"
	if t.Target != "" {
		sub += " and " + t.Target
	}
	if !t.Running && t.Started != "" {
		sub += " · " + dateTime(t.Started)
	}
	out.Children = append(out.Children, speedPanel("Checks", sub, nil, rows, actions...))
	return out
}

func troubleTone(status string) (icon string, tone ui.Tone) {
	switch status {
	case "success", "ok":
		return "check", ui.ToneGood
	case "warning":
		return "alert", ui.ToneWarn
	case "error", "problem":
		return "close", ui.ToneBad
	case "running":
		return "refresh", ui.ToneAccent
	}
	return "info", ui.ToneMuted
}

func troubleRow(s diag.TroubleStep, last bool) ui.Widget {
	icon, tone := troubleTone(s.Status)
	detail := s.Detail
	if s.Status == "running" {
		detail = "Checking..."
	}
	name := &ui.Label{Text: s.Name, Size: 12, Weight: ui.WeightBold, Tone: ui.ToneText}
	text := ui.VBox(3, name, &ui.Label{Text: detail, Size: 12, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.45})
	text.Align, text.Grow, text.Shrink = ui.AlignStretch, 1, true
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{iconWidget(icon, 17, tone), text}}, Axis: ui.AxisRow, Gap: 12, Align: ui.AlignStart}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		st := ui.Style{Padding: ui.Sym(11, 2)}
		if !last {
			st.Border, st.BorderW, st.BorderSides = x.Theme.Line, 1, ui.Sides(false, false, true, false)
		}
		return st
	}
	return b
}

func troubleVerdictCard(e *env, v *diag.TroubleVerdict, links bool) ui.Widget {
	icon, tone := troubleTone(v.Status)
	title := &ui.Label{Text: v.Title, Size: 18, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true, LineHeight: 1.35}
	cause := &ui.Label{Text: v.Cause, Size: 13, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5}
	words := ui.VBox(5, title, cause)
	words.Align, words.Grow, words.Shrink = ui.AlignStretch, 1, true
	head := ui.HBox(14, iconWidget(icon, 24, tone), words)
	head.Align = ui.AlignStart
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{head}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(18, 20), Background: x.Theme.Panel, Border: ui.Mix(toneColor(x, tone), 0.45, x.Theme.Border), BorderW: 1, Radius: x.Theme.Radius}
	}
	if len(v.Actions) == 0 {
		return b
	}
	b.Children = append(b.Children, marginTop(ui.Text("What to try", 13, ui.WeightBold, ui.ToneText), 16))
	for i, a := range v.Actions {
		text := &ui.Label{Text: itoa(i+1) + ". " + a.Text, Size: 13, Tone: ui.ToneText, Wrap: true, LineHeight: 1.45}
		text.Grow, text.Shrink = 1, true
		row := ui.HBox(14, text)
		row.Align = ui.AlignCenter
		if links && a.Page != "" {
			open := ui.NewButton(a.Label, "", ui.BtnDefault, func() { e.troubleOpen(a) })
			open.Small = true
			row.Children = append(row.Children, open)
		}
		b.Children = append(b.Children, marginTop(withMinH(row, 30), 6))
	}
	return b
}

// troubleOpen opens the tool that helps with a suggestion. It fills in the
// target but starts and changes nothing.
func (e *env) troubleOpen(a diag.TroubleAction) {
	switch {
	case isLocalTool(a.Page):
		e.app.State.Set("localTab", a.Page)
		e.navigate("local")
	case a.Page == "discover":
		e.scanNetwork("")
	case a.Target != "":
		e.useTarget(a.Target, a.Page)
	default:
		e.navigate(a.Page)
	}
}

func troubleSnapshot(t *troubleRun) exportdialog.Snapshot {
	s := exportdialog.Snapshot{Title: "Troubleshoot results", Subtitle: orText(t.Target, "Local computer")}
	columns := []resultexport.Column{{ID: "check", Label: "Check"}, {ID: "status", Label: "Status"}, {ID: "detail", Label: "Detail"}}
	if v := t.Verdict; v != nil {
		rows := []resultexport.Row{{ID: "verdict", Values: []string{"Result", v.Title}}, {ID: "cause", Values: []string{"Likely cause", v.Cause}}}
		for i, a := range v.Actions {
			rows = append(rows, resultexport.Row{ID: "try-" + itoa(i), Values: []string{"Try " + itoa(i+1), a.Text}})
		}
		s.Tables = append(s.Tables, simpleResultSnapshot("conclusion", "Conclusion", []resultexport.Column{{ID: "item", Label: "Item"}, {ID: "text", Label: "Text"}}, rows))
	}
	var rows []resultexport.Row
	for _, x := range t.Steps {
		rows = append(rows, resultexport.Row{ID: x.ID, Values: []string{x.Name, statusText(x.Status), x.Detail}})
	}
	s.Tables = append(s.Tables, simpleResultSnapshot("checks", "Checks", columns, rows))
	return s
}
