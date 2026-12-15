package resultexport

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"sort"
	"sync"
)

// DejaVu Sans is distributed under the included Bitstream Vera license. The
// original font is embedded whole, with its name and license tables intact.
//
//go:embed fonts/DejaVuSans.ttf
var pdfFontData []byte

//go:embed fonts/LICENSE.txt
var pdfFontLicense string

type fontGroup struct{ first, last, glyph uint32 }

type reportFont struct {
	units, ascent, descent int
	box                    [4]int
	advances               []uint16
	groups                 []fontGroup
}

var reportFontOnce = sync.OnceValues(func() (*reportFont, error) { return readReportFont(pdfFontData) })

func readReportFont(data []byte) (*reportFont, error) {
	bad := errors.New("The embedded report font could not be read.")
	if len(data) < 12 {
		return nil, bad
	}
	be := binary.BigEndian
	tables := map[string][]byte{}
	n := int(be.Uint16(data[4:]))
	if n > (len(data)-12)/16 {
		return nil, bad
	}
	for i := 0; i < n; i++ {
		r := data[12+i*16 : 28+i*16]
		off, size := uint64(be.Uint32(r[8:])), uint64(be.Uint32(r[12:]))
		if off+size > uint64(len(data)) {
			return nil, bad
		}
		tables[string(r[:4])] = data[off : off+size]
	}
	head, hhea, maxp, hmtx, cmap := tables["head"], tables["hhea"], tables["maxp"], tables["hmtx"], tables["cmap"]
	if len(head) < 54 || len(hhea) < 36 || len(maxp) < 6 || len(cmap) < 4 {
		return nil, bad
	}
	f := &reportFont{units: int(be.Uint16(head[18:])), ascent: int(int16(be.Uint16(hhea[4:]))), descent: int(int16(be.Uint16(hhea[6:])))}
	for i := range f.box {
		f.box[i] = int(int16(be.Uint16(head[36+i*2:])))
	}
	metrics, glyphs := int(be.Uint16(hhea[34:])), int(be.Uint16(maxp[4:]))
	if f.units == 0 || metrics == 0 || metrics > glyphs || len(hmtx) < metrics*4 {
		return nil, bad
	}
	f.advances = make([]uint16, glyphs)
	for i := range f.advances {
		metric := min(i, metrics-1)
		f.advances[i] = be.Uint16(hmtx[metric*4:])
	}
	// The bundled font has a full Unicode format-12 cmap. A platform-0 or
	// Windows UCS-4 table supports supplementary characters as well as BMP.
	count := int(be.Uint16(cmap[2:]))
	if count > (len(cmap)-4)/8 {
		return nil, bad
	}
	for i := 0; i < count; i++ {
		r := cmap[4+i*8 : 12+i*8]
		platform, encoding := be.Uint16(r), be.Uint16(r[2:])
		if platform != 0 && !(platform == 3 && encoding == 10) {
			continue
		}
		off := uint64(be.Uint32(r[4:]))
		if off+16 > uint64(len(cmap)) || be.Uint16(cmap[off:]) != 12 {
			continue
		}
		sub := cmap[off:]
		length, groups := uint64(be.Uint32(sub[4:])), uint64(be.Uint32(sub[12:]))
		if length < 16 || length > uint64(len(sub)) || groups > (length-16)/12 {
			return nil, bad
		}
		last := uint32(0)
		for j := uint64(0); j < groups; j++ {
			g := sub[16+j*12 : 28+j*12]
			fg := fontGroup{be.Uint32(g), be.Uint32(g[4:]), be.Uint32(g[8:])}
			if fg.first > fg.last || (j > 0 && fg.first <= last) || uint64(fg.glyph)+uint64(fg.last-fg.first) >= uint64(glyphs) {
				return nil, bad
			}
			last = fg.last
			f.groups = append(f.groups, fg)
		}
		break
	}
	if len(f.groups) == 0 {
		return nil, bad
	}
	return f, nil
}

func (f *reportFont) glyph(r rune) uint16 {
	code := uint32(r)
	i := sort.Search(len(f.groups), func(i int) bool { return f.groups[i].last >= code })
	if i >= len(f.groups) || code < f.groups[i].first {
		return 0
	}
	return uint16(f.groups[i].glyph + code - f.groups[i].first)
}

func (f *reportFont) width(r rune, size float64) float64 {
	return float64(f.advances[f.glyph(r)]) * size / float64(f.units)
}

func (f *reportFont) scaled(value int) int { return value * 1000 / f.units }
