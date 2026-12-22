package diag

import (
	"errors"
	"io"
)

// Eight concurrent writers may each use up to 4 MiB between space checks.
// Leave more free than the total they could write in that interval.
const (
	spaceCheckInterval = 4 << 20
	downloadReserve    = 64 << 20
)

var temporaryDownloads = make(chan struct{}, 8)

type limitedDownload struct {
	dst        io.Writer
	left       int64
	dir        string
	untilCheck int64
}

func beginTemporaryDownload(dir string, dst io.Writer, n int64) (*limitedDownload, error) {
	select {
	case temporaryDownloads <- struct{}{}:
		return &limitedDownload{dir: dir, dst: dst, left: n}, nil
	default:
		return nil, errors.New("too many temporary downloads in progress")
	}
}

func (w *limitedDownload) release() { <-temporaryDownloads }

func (w *limitedDownload) Write(b []byte) (int, error) {
	size := int64(len(b))
	if size > w.left {
		return 0, errors.New("file exceeds the download limit")
	}
	if w.dir != "" && w.untilCheck < size {
		free, err := availableDownloadSpace(w.dir)
		if err != nil {
			return 0, err
		}
		if free < downloadReserve+uint64(size) {
			return 0, errors.New("not enough free space for a temporary download")
		}
		w.untilCheck = spaceCheckInterval
	}
	n, err := w.dst.Write(b)
	w.left -= int64(n)
	w.untilCheck -= int64(n)
	return n, err
}
