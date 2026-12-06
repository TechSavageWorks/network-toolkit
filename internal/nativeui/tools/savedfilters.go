package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// Saved filters (saved-result-filters.js): versioned, tool-scoped presets
// of a result list's query and filter options, in the shared state key
// savedResultFilters. No results, credentials or run actions are saved.

const (
	sfVersion     = 1
	sfMaxFilters  = 64
	sfMaxPerScope = 20
	sfMaxUnits    = 262144
)

var (
	sfScopeRe  = regexp.MustCompile(`^(?:network|result):[a-z][a-z0-9_-]*(?::[a-zA-Z0-9_.:-]+)?$`)
	sfBadScope = regexp.MustCompile(`(?:^|:)(?:__proto__|constructor|prototype)(?::|$)`)
	sfTokenRe  = regexp.MustCompile(`^[-\w .]*$`)
	sfIDRe     = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)
	sfStats    = map[string]bool{"": true, "sent": true, "received": true, "loss": true, "minimum": true, "average": true, "maximum": true, "jitter": true}
)

func sfSafeScope(s string) bool {
	return len(s) <= 200 && sfScopeRe.MatchString(s) && !sfBadScope.MatchString(s)
}

// sfFilter is one saved filter's options; a network scope uses Query,
// Status and RespondedOnly, a result scope Query, LegacyStatus, Status,
// Type and Statistic.
type sfFilter struct {
	Query         string
	LegacyStatus  string
	Status        string
	Type          string
	Statistic     string
	RespondedOnly bool
}

type sfRow struct {
	ID, Name string
	Filter   sfFilter
}

func sfNetwork(scope string) bool { return strings.HasPrefix(scope, "network:") }

// sfUnits counts a query as the page does (UTF-16 code units).
func sfUnits(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

// cleanFilter is cleanFilter: nil when anything is unsupported.
func sfClean(v map[string]any, scope string) *sfFilter {
	if v == nil {
		return nil
	}
	network := sfNetwork(scope)
	limit := 300
	if network {
		limit = 32768
	}
	q, ok := v["query"].(string)
	if v["query"] == nil {
		q, ok = "", true
	}
	if !ok || sfUnits(q) > limit {
		return nil
	}
	q = strings.NewReplacer("\r", " ", "\n", " ", " ", " ", " ", " ").Replace(q)
	f := &sfFilter{Query: q}
	token := func(key string) (string, bool) {
		raw, present := v[key]
		if !present || raw == nil {
			return "all", true
		}
		s, ok := raw.(string)
		if !ok || len(s) > 100 || !sfTokenRe.MatchString(s) {
			return "", false
		}
		if s == "" {
			s = "all"
		}
		return s, true
	}
	if network {
		if f.Status, ok = token("status"); !ok {
			return nil
		}
		f.RespondedOnly = v["respondedOnly"] == true
		return f
	}
	if f.LegacyStatus, ok = token("legacyStatus"); !ok {
		return nil
	}
	if f.Status, ok = token("status"); !ok {
		return nil
	}
	if f.Type, ok = token("type"); !ok {
		return nil
	}
	st, _ := v["statistic"].(string)
	if v["statistic"] != nil {
		if _, isStr := v["statistic"].(string); !isStr {
			return nil
		}
	}
	if !sfStats[st] {
		return nil
	}
	f.Statistic = st
	return f
}

func (f sfFilter) json(scope string) map[string]any {
	if sfNetwork(scope) {
		return map[string]any{"query": f.Query, "status": f.Status, "respondedOnly": f.RespondedOnly}
	}
	return map[string]any{"query": f.Query, "legacyStatus": f.LegacyStatus, "status": f.Status, "type": f.Type, "statistic": f.Statistic}
}

// sfStore is normalize(state.savedResultFilters): scopes in sorted order.
type sfStore struct {
	scopes map[string][]sfRow
}

func (e *env) savedFilters() sfStore {
	var raw struct {
		Version any                        `json:"version"`
		Scopes  map[string]json.RawMessage `json:"scopes"`
	}
	st := sfStore{scopes: map[string][]sfRow{}}
	e.app.State.Get("savedResultFilters", &raw)
	if v, ok := raw.Version.(float64); !ok || v != sfVersion {
		return st
	}
	keys := make([]string, 0, len(raw.Scopes))
	for k := range raw.Scopes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	count, units := 0, 0
	for _, scope := range keys {
		if !sfSafeScope(scope) {
			continue
		}
		names, ids := map[string]bool{}, map[string]bool{}
		var rows []sfRow
		var list []any
		_ = json.Unmarshal(raw.Scopes[scope], &list)
		for _, item := range list {
			r, _ := item.(map[string]any)
			if count >= sfMaxFilters || len(rows) >= sfMaxPerScope {
				break
			}
			name, _ := r["name"].(string)
			name = strings.TrimSpace(name)
			id, _ := r["id"].(string)
			fm, _ := r["filter"].(map[string]any)
			f := sfClean(fm, scope)
			folded := strings.ToLower(name)
			if name == "" || sfUnits(name) > 80 || !sfIDRe.MatchString(id) || f == nil || names[folded] || ids[id] || units+sfUnits(f.Query) > sfMaxUnits {
				continue
			}
			names[folded], ids[id] = true, true
			rows = append(rows, sfRow{ID: id, Name: name, Filter: *f})
			units += sfUnits(f.Query)
			count++
		}
		if len(rows) > 0 {
			st.scopes[scope] = rows
		}
	}
	return st
}

func (e *env) saveSavedFilters(st sfStore) {
	scopes := map[string]any{}
	for scope, rows := range st.scopes {
		if len(rows) == 0 {
			continue
		}
		list := make([]any, len(rows))
		for i, r := range rows {
			list[i] = map[string]any{"id": r.ID, "name": r.Name, "filter": r.Filter.json(scope)}
		}
		scopes[scope] = list
	}
	_ = e.app.State.Set("savedResultFilters", map[string]any{"version": sfVersion, "scopes": scopes})
}

// sfButton reads its count on every layout (refreshCounts).
type sfButton struct {
	*xbtn
	update func()
}

func (b *sfButton) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	b.update()
	return b.xbtn.Measure(x, avail)
}

// mutate is mutate(scope, action, …): it returns the row's id.
func (e *env) mutateSavedFilter(scope, action, id, name string, filter *sfFilter, confirm bool) (string, error) {
	if !sfSafeScope(scope) {
		return "", errors.New("This filter scope is not supported.")
	}
	st := e.savedFilters()
	rows := st.scopes[scope]
	index := -1
	for i, r := range rows {
		if r.ID == id {
			index = i
		}
	}
	label := strings.TrimSpace(name)
	if action != "create" && index < 0 {
		return "", errors.New("That saved filter no longer exists.")
	}
	if action == "create" || action == "rename" {
		if label == "" || sfUnits(label) > 80 {
			return "", errors.New("Enter a filter name from 1 to 80 characters.")
		}
		for i, r := range rows {
			if strings.ToLower(r.Name) == strings.ToLower(label) && i != index {
				return "", errors.New("That name already exists in this tool. Choose another name, or select the existing filter and use Update saved.")
			}
		}
	}
	switch action {
	case "create", "update":
		var clean *sfFilter
		if filter != nil {
			clean = sfClean(filter.json(scope), scope)
		}
		if clean == nil {
			return "", errors.New("The filter contains unsupported options or an oversized query.")
		}
		if action == "update" && !confirm {
			return "", errors.New("Confirm Update saved before replacing its filter options.")
		}
		if action == "create" {
			total := 0
			for _, r := range st.scopes {
				total += len(r)
			}
			if len(rows) >= sfMaxPerScope || total >= sfMaxFilters {
				return "", errors.New("Saved filter limit reached (20 per tool, 64 total). Delete a filter first.")
			}
			id = "filter-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.FormatInt(rand.Int63n(78364164096), 36)
			rows = append(rows, sfRow{ID: id, Name: label, Filter: *clean})
		} else {
			rows[index].Filter = *clean
		}
	case "rename":
		rows[index].Name = label
	case "delete":
		if !confirm {
			return "", errors.New("Confirm Delete before removing the saved filter.")
		}
		rows = append(rows[:index:index], rows[index+1:]...)
	default:
		return "", errors.New("Unknown saved filter action.")
	}
	st.scopes[scope] = rows
	units := 0
	for _, rs := range st.scopes {
		for _, r := range rs {
			units += sfUnits(r.Filter.Query)
		}
	}
	if units > sfMaxUnits {
		return "", errors.New("Saved queries exceed the combined limit. Shorten or delete a saved filter first.")
	}
	e.saveSavedFilters(st)
	return id, nil
}

// sfContext is a list the button belongs to: its scope, the options in
// use now, and how to load a saved filter into it.
type sfContext struct {
	scope   string
	compact bool
	// network is the discovery toolbar's button (its 10 px, 33 px look).
	network bool
	capture func() *sfFilter
	apply   func(f sfFilter) error
}

// savedFilterButton is button(context): "Saved filters (n)".
func (e *env) savedFilterButton(c *sfContext) ui.Widget {
	size, h := 11.0, 29.0
	if c.network {
		size, h = 10, 33
	}
	b := &sfButton{xbtn: newXbtn("", "", "ghost", size, 9, h, nil)}
	b.Tooltip = "Save and reuse query and filter options for this tool only"
	update := func() {
		n := len(e.savedFilters().scopes[c.scope])
		if c.compact {
			b.Text = fmt.Sprintf("Saved (%d)", n)
		} else {
			b.Text = fmt.Sprintf("Saved filters (%d)", n)
		}
		b.Label = fmt.Sprintf("Saved filters for %s (%d)", c.scope, n)
	}
	b.update = update
	update()
	b.OnClick = func() { e.savedFiltersDialog(c, update) }
	return b
}

// summary is summary(filter, scope): a two-column list of the options.
func sfSummary(f *sfFilter, scope string) ui.Widget {
	if f == nil {
		return ui.VBox(0)
	}
	g := &Grid{Cols: []GridCol{{Fr: 1, Min: 90}, {Fr: 2}}, Gap: 12, RowGap: 5}
	add := func(k, v string, _ bool) {
		g.Children = append(g.Children, &ui.Label{Text: k, Size: 12, Tone: ui.ToneMuted, Wrap: true},
			&ui.Label{Text: v, Size: 12, Wrap: true})
	}
	q := f.Query
	if q == "" {
		q = "(empty: all text)"
	}
	add("Query", q, false)
	none := func(s string) string {
		if s == "" {
			return "None"
		}
		return s
	}
	if sfNetwork(scope) {
		add("Outcome", none(f.Status), false)
		yes := "No"
		if f.RespondedOnly {
			yes = "Yes"
		}
		add("Responded / resolved only", yes, false)
	} else {
		add("List status", none(f.LegacyStatus), false)
		add("Detailed status", none(f.Status), false)
		add("Type", none(f.Type), false)
		add("Statistic", none(f.Statistic), false)
	}
	w := ui.VBox(0, g)
	w.Align = ui.AlignStretch
	w.Style.Padding = ui.Insets{Top: 10, Bottom: 10}
	return w
}

func sfBox(d *ui.Disclosure) ui.Widget {
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{d}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(9), Border: x.Theme.Line, BorderW: 1, Radius: 6}
	}
	return b
}

// savedFiltersDialog is draw()/open(): choose, load, save, rename, update
// and delete this tool's saved filters.
func (e *env) savedFiltersDialog(c *sfContext, recount func()) {
	if lastCtx == nil {
		return
	}
	selected, pending, name := "", "", ""
	var dlg *ui.Dialog
	body := ui.VBox(0)
	body.Align = ui.AlignStretch
	nameField := ui.NewTextField("Name for Save as new or Rename", func(v string) { name = v })
	nameField.Height, nameField.FontSize = 32, 13
	var btns map[string]*ui.Button
	var draw func(msg string, bad bool)
	act := func(op string) {
		defer recount()
		switch op {
		case "load":
			st := e.savedFilters()
			var row *sfRow
			for i := range st.scopes[c.scope] {
				if st.scopes[c.scope][i].ID == selected {
					row = &st.scopes[c.scope][i]
				}
			}
			if row == nil {
				draw("Choose a saved filter first.", true)
				return
			}
			if f := sfClean(row.Filter.json(c.scope), c.scope); f == nil {
				draw("This saved filter is not compatible with this tool.", true)
				return
			} else if err := c.apply(*f); err != nil {
				draw(err.Error(), true)
				return
			}
			dlg.Close()
			e.toast("Loaded filter: "+row.Name+". No scan or connection started.", "success")
			return
		case "update", "delete":
			pending = op
			draw("", false)
			return
		case "cancel-confirm":
			pending = ""
			draw("", false)
			return
		}
		actual, confirm := op, false
		if op == "confirm" {
			actual, confirm = pending, true
		}
		if actual == "" {
			return
		}
		target := selected
		if actual == "create" {
			target = ""
		}
		id, err := e.mutateSavedFilter(c.scope, actual, target, name, c.capture(), confirm)
		if err != nil {
			draw(err.Error(), true)
			return
		}
		if actual == "delete" {
			selected = ""
		} else {
			selected = id
		}
		pending = ""
		msg := "Saved filter deleted."
		if actual != "delete" {
			msg = "Saved filter " + map[string]string{"rename": "renamed.", "update": "updated.", "create": "created."}[actual] + " Active filters were not changed."
		}
		draw(msg, false)
	}
	draw = func(msg string, bad bool) {
		rows := e.savedFilters().scopes[c.scope]
		var sel *sfRow
		opts := []ui.Option{{Value: "", Text: "Choose a saved filter…"}}
		for i, r := range rows {
			opts = append(opts, ui.Option{Value: r.ID, Text: r.Name})
			if r.ID == selected {
				sel = &rows[i]
			}
		}
		if sel == nil {
			selected = ""
		}
		intro := &ui.Label{Text: "Scope: " + c.scope + ". Saves only the query and options shown below. No result rows, credentials, scan settings, sorting or connections are saved.", Size: 13, Wrap: true, LineHeight: 1.5}
		cur := ui.NewDisclosure("Current filter options", false, sfSummary(c.capture(), c.scope))
		choice := ui.NewSelect(opts, selected, func(v string) {
			selected, pending, name = v, "", ""
			for _, r := range e.savedFilters().scopes[c.scope] {
				if r.ID == v {
					name = r.Name
				}
			}
			nameField.SetValue(name)
			draw("", false)
		})
		choice.Height = 32
		choice.Label = "Saved filter"
		kids := []ui.Widget{intro, marginTopW(sfBox(cur), 12), marginTopW(formField("Saved filter", choice, ""), 12), marginTopW(formField("Name", nameField, ""), 12)}
		if sel != nil {
			kids = append(kids, marginTopW(sfBox(ui.NewDisclosure("Saved options: "+sel.Name, true, sfSummary(&sel.Filter, c.scope))), 12))
		}
		if msg != "" {
			l := &ui.Label{Text: msg, Size: 12, Wrap: true}
			if bad {
				l.Tone = ui.ToneBad
			}
			kids = append(kids, marginTopW(l, 12))
		}
		if pending != "" {
			text := "Delete the selected saved filter? Current results and active filters are unchanged."
			verb := "Confirm delete"
			if pending == "update" {
				text, verb = "Replace the selected saved filter with the current options?", "Confirm update"
			}
			yes := ui.NewButton(verb, "", ui.BtnDefault, func() { act("confirm") })
			no := ui.NewButton("Keep saved filter", "", ui.BtnGhost, func() { act("cancel-confirm") })
			yes.Small, no.Small = true, true
			row := &ui.Box{Node: ui.Node{Children: []ui.Widget{&ui.Label{Text: text, Size: 12, Wrap: true}, yes, no}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8, Wrap: true, RowGap: 8}
			kids = append(kids, marginTopW(noticeBox("warn", row), 12))
		}
		body.Children = kids
		for _, k := range []string{"load", "rename", "update", "delete"} {
			btns[k].Disabled = sel == nil
		}
	}
	btns = map[string]*ui.Button{}
	mk := func(text, op string, kind ui.ButtonKind) *ui.Button {
		b := ui.NewButton(text, "", kind, func() { act(op) })
		btns[op] = b
		return b
	}
	close := ui.NewButton("Close", "", ui.BtnGhost, func() { dlg.Close() })
	foot := &ui.Box{Node: ui.Node{Children: []ui.Widget{mk("Save as new", "create", ui.BtnDefault), mk("Load", "load", ui.BtnPrimary),
		mk("Rename", "rename", ui.BtnGhost), mk("Update saved", "update", ui.BtnGhost), mk("Delete", "delete", ui.BtnDanger), close}, Grow: 1},
		Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 7, Wrap: true, RowGap: 7}
	draw("", false)
	dlg = ui.NewDialog("Saved filters", body, foot)
	dlg.Wide = true
	dlg.Show(lastCtx)
}

func marginTopW(w ui.Widget, px float64) ui.Widget {
	b := ui.VBox(0, w)
	b.Align = ui.AlignStretch
	b.Style.Padding = ui.Insets{Top: px}
	return b
}

// listSavedButton is resultControl(config) for a data list: a job's result
// list (cards only for Device check).
func (e *env) listSavedButton(d *DataList) ui.Widget {
	cfg := d.cfg
	parts := strings.Split(cfg.View, ":")
	if !cfg.Saved || !sfSafeScope(cfg.View) || len(parts) < 2 || (cfg.Card != nil && parts[1] != "quick") {
		return nil
	}
	tool := parts[1]
	c := &sfContext{scope: cfg.View, compact: cfg.Graph}
	c.capture = func() *sfFilter {
		lp := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
		rp := e.resultFilter(cfg.View)
		return sfClean(map[string]any{"query": lp.Query, "legacyStatus": lp.Status, "status": rp.Status, "type": rp.Type, "statistic": rp.Statistic}, cfg.View)
	}
	c.apply = func(f sfFilter) error {
		legacy := []string{"all"}
		if cfg.StatusOptions != nil {
			legacy = nil
			for _, o := range cfg.StatusOptions {
				legacy = append(legacy, o[0])
			}
		}
		if !contains(legacy, f.LegacyStatus) {
			return errors.New("The saved list status is not supported by this result view. Current filters are unchanged.")
		}
		want := rfPref{Status: f.Status, Type: f.Type, Statistic: f.Statistic}
		if normalizeRF(want) != want {
			return errors.New("The saved Status, Type or statistic uses an incompatible format. Current filters are unchanged.")
		}
		if f.Statistic != "" && !cfg.Graph && !contains([]string{"ping", "monitor", "trace"}, tool) {
			return errors.New("This result view does not support the saved measurement statistic. Current filters are unchanged.")
		}
		lp := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
		lp.Query, lp.Status = f.Query, f.LegacyStatus
		e.saveListPref(cfg.View, lp)
		e.setResultFilter(cfg.View, want)
		d.query.SetValue(f.Query)
		if d.statusSel != nil {
			d.statusSel.Value = f.LegacyStatus
		}
		d.page = 0
		if cfg.AfterFilter != nil {
			cfg.AfterFilter()
		} else {
			d.Refresh()
		}
		return nil
	}
	return e.savedFilterButton(c)
}

// savedFilters is networkControl(job): the discovery list's saved filters.
func (w *discoverWorkspace) savedFilters() ui.Widget {
	e := w.e
	const scope = "network:discover"
	c := &sfContext{scope: scope, network: true}
	c.capture = func() *sfFilter {
		f := e.discoverFilter()
		return sfClean(map[string]any{"query": f.Query, "status": f.Status, "respondedOnly": f.RespondedOnly}, scope)
	}
	c.apply = func(f sfFilter) error {
		allowed := []string{"all", "responded", "finished", "open", "vendor", "model"}
		if !w.snap.legacy {
			allowed = append(allowed, "no_response", "error", "cancelled")
		}
		if !contains(allowed, f.Status) {
			return errors.New("This saved outcome is not supported by this older result format. Choose a compatible result; the current filter is unchanged.")
		}
		p := e.discoverFilter()
		p.Query, p.Status, p.RespondedOnly = f.Query, f.Status, f.RespondedOnly
		e.saveListPref(scope, p)
		w.refresh()
		return nil
	}
	return e.savedFilterButton(c)
}
