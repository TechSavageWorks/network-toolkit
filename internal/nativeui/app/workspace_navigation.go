package app

import "networktoolkit/internal/nativeui/appstate"

// activePage is per-window, not cross-program shared data: Classic and Native
// main windows open the same workspace settings, while detached and standalone
// tools do not change where the main window starts.
const workspacePageKey = "activePage"

func (s *Shell) connectWorkspaceNavigation(store *appstate.Store) {
	s.workspaceState = store
	applied := false
	restore := func() {
		if applied || !store.Loaded() {
			return
		}
		applied = true
		if s.navigatedBeforeLoad {
			// An explicit click or file-open request that arrived while loading
			// wins over the previous run's selection.
			s.rememberWorkspacePage()
			return
		}
		page := store.String(workspacePageKey, "overview")
		switch page {
		case "sshbrowser":
			page = "sftp"
			var modes map[string]string
			if !store.Get("transferModes", &modes) || modes == nil {
				modes = map[string]string{}
			}
			modes["sftp"] = "client"
			store.Set("transferModes", modes)
		case "local":
			if store.String("localTab", "") == "editor" {
				page = "editor"
			}
		case "ipconfig", "routes", "arp", "connections", "wifi":
			store.Set("localTab", page)
			page = "local"
		}
		if _, transferable := transferInfo[page]; transferable {
			if store.String("fileTransferProtocol", "") != page {
				store.Set("fileTransferProtocol", page)
			}
			if p, ok := s.built["sftp"].(*transferPage); ok && p.proto != page {
				p.setProtocol(page)
			}
			page = "sftp"
		}
		if _, supported := pages[page]; supported && s.Active != page {
			// Do not invoke the page's navigation command or select a result by
			// starting a diagnostic. Build the view from existing settings.
			s.showWorkspacePage(page)
		}
	}
	store.Subscribe(workspacePageKey, restore)
	restore()
}

func (s *Shell) rememberWorkspacePage() {
	store := s.workspaceState
	if store == nil || s.app != "" || s.view != nil {
		return
	}
	page := s.Active
	if _, supported := pages[page]; !supported {
		return
	}
	if !store.Loaded() {
		s.navigatedBeforeLoad = true
		return
	}
	if page == "sftp" {
		if p, ok := s.built[page].(*transferPage); ok {
			if _, supported := transferInfo[p.proto]; supported {
				page = p.proto
			}
		}
	}
	if store.String(workspacePageKey, "") != page {
		store.Set(workspacePageKey, page)
	}
}
