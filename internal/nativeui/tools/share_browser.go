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

// shareLevel is what a location in the share browser lists.
type shareLevel int

const (
	shareNetwork shareLevel = iota // computers on the network
	shareServer                    // one server's shared folders
	shareFolder                    // the subfolders of a shared folder
)

// An empty location lists the network's computers, a bare server lists its
// shares, and a full share path lists only its directories.
func shareBrowsePath(input string) (string, shareLevel, error) {
	name := strings.TrimSpace(input)
	if strings.HasPrefix(name, `\\`) {
		name = name[2:]
	}
	name = strings.TrimRight(name, `\`)
	if name == "" {
		return "", shareNetwork, nil
	}
	host, _, folder := strings.Cut(name, `\`)
	if host == "" || host == "." || host == ".." || strings.ContainsAny(host, "/:@?*\"<>|\x00\r\n ") {
		return "", shareNetwork, errors.New("Enter a server name or a Windows share path, or clear the box to list computers on the network.")
	}
	path := `\\` + name
	if !folder {
		return path, shareServer, nil
	}
	if err := speedtest.ValidateShare(path); err != nil {
		return "", shareNetwork, err
	}
	return path, shareFolder, nil
}

func listShareFolders(path string, level shareLevel) ([]string, error) {
	switch level {
	case shareNetwork:
		return networkComputers()
	case shareServer:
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

func (p *speedTestPage) openShareBrowser(list func(string, shareLevel) ([]string, error)) *ui.Dialog {
	if lastCtx == nil {
		return nil
	}
	address := ui.NewTextField("Server name or network share path", nil)
	address.Label = "Server or share path"
	address.SetValue(p.sharePath.Value)
	results := ui.VBox(4)
	results.Align = ui.AlignStretch
	note := helpLine("Enter a server name to list its shares, enter a known share path, or leave the box empty to list computers on the network.")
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
		} else if current != "" {
			open("") // From a server back to the network's computers.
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
	address.OnChange = func(value string) {
		reset()
		note.Text = "Select Browse to open this location."
		if strings.TrimSpace(value) == "" {
			note.Text = "Select Browse to list computers on the network."
		}
		p.invalidate()
	}
	open = func(input string) {
		reset()
		path, level, err := shareBrowsePath(input)
		if err != nil {
			note.Text = err.Error()
			p.invalidate()
			return
		}
		address.SetValue(path)
		request := generation
		where := path
		if level == shareNetwork {
			where = "the network"
			note.Text = "Looking for computers on the network…"
		} else {
			note.Text = "Loading " + path + "…"
		}
		slow = time.AfterFunc(8*time.Second, func() {
			p.e.shell.Post(func() {
				if generation == request {
					note.Text = "Windows is still waiting for " + where + ". You can enter a server name or known share path, or cancel."
					p.invalidate()
				}
			})
		})
		p.invalidate()
		go func() {
			names, err := list(path, level)
			sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
			p.e.shell.Post(func() {
				if generation != request {
					return
				}
				stopNotice()
				generation++ // Ignore a queued slow notice after the result arrives.
				if err != nil {
					note.Text = "Could not browse " + where + ". " + err.Error() + " Enter a known share path or check your Windows access."
				} else {
					current = path
					use.Disabled = level != shareFolder
					up.Disabled = level == shareNetwork
					switch {
					case level == shareNetwork && len(names) == 0:
						note.Text = "No computers were found on the network. Enter a server name above and select Browse."
					case level == shareNetwork:
						note.Text = fmt.Sprintf("%d computers. Choose one to see its shared folders, or enter a server name above.", len(names))
					case level == shareServer && len(names) == 0:
						note.Text = "No disk shares were listed. Enter a known share path to open it directly."
					case level == shareServer:
						note.Text = fmt.Sprintf("%d shared folders. Choose one to open it.", len(names))
					default:
						note.Text = fmt.Sprintf("%d subfolders. Open one or use this folder.", len(names))
					}
					for _, name := range names {
						child, icon := path+`\`+name, "folder"
						if level == shareNetwork {
							child, icon = `\\`+name, "server"
							if target, kind, err := shareBrowsePath(child); err != nil || kind != shareServer || target != child {
								continue
							}
						} else if filepath.Base(name) != name || speedtest.ValidateShare(child) != nil {
							continue
						}
						row := ui.NewButton(name, icon, ui.BtnDefault, func() { open(child) })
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
	// Start browsing right away: the saved share, or the network's computers.
	open(address.Value)
	return dlg
}
