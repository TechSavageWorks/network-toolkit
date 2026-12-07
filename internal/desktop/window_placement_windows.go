//go:build windows

package desktop

import "path/filepath"

// LoadWindowPlacement reads the window place saved in dataDir, the same
// Network_Toolkit.window.json the WebView2 window keeps, so both interfaces
// open where the other closed. The frame is fitted into the work area of the
// monitor it was on (or the nearest one), at least minimumWidth by
// minimumHeight pixels. ok is false when nothing usable was saved.
func LoadWindowPlacement(dataDir string, minimumWidth, minimumHeight int32) (bounds Rect, maximized, ok bool) {
	if dataDir == "" {
		return Rect{}, false, false
	}
	saved, err := readWindowState(filepath.Join(dataDir, windowStateFilename))
	if err != nil {
		return Rect{}, false, false
	}
	return fitWindowBounds(saved.Bounds, workAreaFor(saved.Bounds), minimumWidth, minimumHeight), saved.Maximized, true
}

// SaveWindowPlacement saves the window's normal frame and whether it is
// maximized in dataDir (read back by LoadWindowPlacement and by the WebView2
// window).
func SaveWindowPlacement(dataDir string, bounds Rect, maximized bool) error {
	if dataDir == "" {
		return nil
	}
	return writeWindowState(filepath.Join(dataDir, windowStateFilename), windowState{Version: 1, Bounds: bounds, Maximized: maximized})
}
