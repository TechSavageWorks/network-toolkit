package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/speedtest"
)

// A bare server lists its shares. A full share path lists only its directories.
func shareBrowsePath(input string) (string, bool, error) {
	name := strings.TrimSpace(input)
	if strings.HasPrefix(name, `\\`) {
		name = name[2:]
	}
	name = strings.TrimRight(name, `\`)
	host, _, folder := strings.Cut(name, `\`)
	if host == "" || host == "." || host == ".." || strings.ContainsAny(host, "/:@?*\"<>|\x00\r\n ") {
		return "", false, errors.New("Enter a server name or a Windows share path.")
	}
	path := `\\` + name
	if folder {
		if err := speedtest.ValidateShare(path); err != nil {
			return "", false, err
		}
	}
	return path, !folder, nil
}

func listShareFolders(path string, server bool) ([]string, error) {
	if server {
		return serverDiskShares(path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func (p *speedTestPage) openShareBrowser(list func(string, bool) ([]string, error)) *ui.Dialog {
	if lastCtx == nil {
		return nil
	}
	address := ui.NewTextField("Server name or network share path", nil)
	address.Label = "Server or share path"
	address.SetValue(p.sharePath.Value)
	results := ui.VBox(4)
	results.Align = ui.AlignStretch
	note := helpLine("Enter a server name to list its shares, or enter a known share path.")
	var dlg *ui.Dialog
	var open func(string)
	current := ""
	generation := 0
	var slow *time.Timer
	stopNotice := func() {
		if slow != nil {
			slow.Stop()
			slow = nil
		}
	}
	use := ui.NewButton("Use this folder", "check", ui.BtnPrimary, func() {
		if current == "" || speedtest.ValidateShare(current) != nil {
			return
		}
		p.sharePath.SetValue(current)
		dlg.Close()
		p.invalidate()
	})
	use.Disabled = true
	up := ui.NewButton("Up", "arrowUp", ui.BtnDefault, func() {
		if index := strings.LastIndex(current, `\`); index > 1 {
			open(current[:index])
		}
	})
	up.Disabled = true
	reset := func() {
		stopNotice()
		generation++
		current = ""
		use.Disabled = true
		up.Disabled = true
		results.Children = nil
	}
	address.OnChange = func(string) { reset(); note.Text = "Select Browse to open this location."; p.invalidate() }
	open = func(input string) {
		reset()
		path, server, err := shareBrowsePath(input)
		if err != nil {
			note.Text = err.Error()
			p.invalidate()
			return
		}
		address.SetValue(path)
		request := generation
		note.Text = "Loading " + path + "…"
		slow = time.AfterFunc(8*time.Second, func() {
			p.e.shell.Post(func() {
				if generation == request {
					note.Text = "Windows is still waiting for " + path + ". You can enter another known share path or cancel."
					p.invalidate()
				}
			})
		})
		p.invalidate()
		go func() {
			names, err := list(path, server)
			sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
			p.e.shell.Post(func() {
				if generation != request {
					return
				}
				stopNotice()
				generation++ // Ignore a queued slow notice after the result arrives.
				if err != nil {
					note.Text = "Could not browse " + path + ". " + err.Error() + " Enter a known share path or check your Windows access."
				} else {
					current = path
					use.Disabled = server
					up.Disabled = server
					if server {
						note.Text = fmt.Sprintf("%d shared folders. Choose one to open it.", len(names))
					} else {
						note.Text = fmt.Sprintf("%d subfolders. Open one or use this folder.", len(names))
					}
					if server && len(names) == 0 {
						note.Text = "No disk shares were listed. Enter a known share path to open it directly."
					}
					for _, name := range names {
						child := path + `\` + name
						if filepath.Base(name) != name || speedtest.ValidateShare(child) != nil {
							continue
						}
						row := ui.NewButton(name, "folder", ui.BtnDefault, func() { open(child) })
						results.Children = append(results.Children, row)
					}
				}
				p.invalidate()
			})
		}()
	}
	browse := ui.NewButton("Browse", "folder", ui.BtnDefault, func() { open(address.Value) })
	address.OnEnter = browse.OnClick
	cancel := ui.NewButton("Cancel", "", ui.BtnDefault, func() { dlg.Close() })
	body := ui.VBox(10, speedField("Server or share path", address, 0), ui.HBox(8, browse, up), note, results)
	body.Align = ui.AlignStretch
	dlg = ui.NewDialog("Browse server shares", body, cancel, use)
	dlg.OnClose = func() { stopNotice(); generation++ }
	dlg.Show(lastCtx)
	return dlg
}
