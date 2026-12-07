//go:build windows

package win32

import (
	"sync"
	"unsafe"
)

var pCreateCursor = user32.NewProc("CreateCursor")

var (
	copyCursorOnce sync.Once
	copyCursor     uintptr
)

// terminalCopyCursor matches Classic's standard copy cursor: an arrow with
// a plus badge, not the hand used for hyperlinks. The monochrome masks keep
// the outline legible on both light and dark terminal palettes.
func terminalCopyCursor() uintptr {
	copyCursorOnce.Do(func() {
		const size = 32
		art := [...]string{
			"#",
			"##",
			"#.#",
			"#..#",
			"#...#",
			"#....#",
			"#.....#",
			"#......#",
			"#.......#",
			"#........#",
			"#.....#####",
			"#..#..#",
			"#.# #..#   ###########",
			"##  #..#   #.........#",
			"#    #..#  #....#....#",
			"     #..#  #....#....#",
			"      ###  #..#####..#",
			"           #....#....#",
			"           #....#....#",
			"           #.........#",
			"           ###########",
		}
		var and, xor [size * size / 8]byte
		for i := range and {
			and[i] = 0xff // AND 1 / XOR 0 leaves the screen unchanged.
		}
		for y, row := range art {
			for x, pixel := range row {
				if pixel != '#' && pixel != '.' {
					continue
				}
				i, bit := y*size/8+x/8, byte(0x80>>(x%8))
				and[i] &^= bit
				if pixel == '.' {
					xor[i] |= bit
				}
			}
		}
		// The masks are copied by CreateCursor; the cached handle lives as
		// long as this process, just like the shared standard cursors.
		copyCursor, _, _ = pCreateCursor.Call(call(pGetModuleHandleW, 0), 0, 0, size, size,
			uintptr(unsafe.Pointer(&and[0])), uintptr(unsafe.Pointer(&xor[0])))
	})
	return copyCursor
}
