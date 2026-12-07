//go:build windows

package win

import (
	"math"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// The icons are made in memory, never written to a file: the exe's own
// icon (agent/winres, resource ID 1) at the size Windows wants, with a dot
// in its lower right corner for every state but Connected (part 29).

type bitmapInfoHeader struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	SizeImage     uint32
	XPels, YPels  int32
	Used, Import  uint32
}

type iconInfo struct {
	Icon        int32
	X, Y        uint32
	Mask, Color uintptr
}

// dotColor is the dot of each picture (BGR as Windows stores it), and
// whether there is one.
func dotColor(i tray.Icon) (b, g, r byte, ok bool) {
	switch i {
	case tray.IconAttention:
		return 0x00, 0xB7, 0xF5, true // yellow
	case tray.IconUpdate:
		return 0xF6, 0x7B, 0x2F, true // blue
	case tray.IconUpdating:
		return 0x8A, 0x8A, 0x8A, true // grey
	}
	return 0, 0, 0, false
}

// basePixels is the exe's icon at size×size as BGRA rows, top first. Without
// that icon (a test program) it draws a plain apricot disc.
func basePixels(size int) []byte {
	px := make([]byte, size*size*4)
	const imageIcon = 1
	h := user("LoadImageW", instance(), 1, imageIcon, uintptr(size), uintptr(size), 0)
	if h != 0 {
		defer user("DestroyIcon", h)
		var ii iconInfo
		if user("GetIconInfo", h, uintptr(unsafe.Pointer(&ii))) != 0 {
			defer gdi("DeleteObject", ii.Color)
			defer gdi("DeleteObject", ii.Mask)
			bi := bitmapInfoHeader{Width: int32(size), Height: -int32(size), Planes: 1, Bits: 32}
			bi.Size = uint32(unsafe.Sizeof(bi))
			dc := user("GetDC", 0)
			n := gdi("GetDIBits", dc, ii.Color, 0, uintptr(size), uintptr(unsafe.Pointer(&px[0])), uintptr(unsafe.Pointer(&bi)), 0)
			user("ReleaseDC", 0, dc)
			if int(n) == size && hasAlpha(px) {
				return px
			}
		}
	}
	f := float64(size)
	for y := range size {
		for x := range size {
			d := math.Hypot(float64(x)+0.5-f/2, float64(y)+0.5-f/2) - f*0.46
			a := cover(d)
			i := (y*size + x) * 4
			px[i], px[i+1], px[i+2], px[i+3] = 0x85, 0xAD, 0xFF, byte(a*255)
		}
	}
	return px
}

func hasAlpha(px []byte) bool {
	for i := 3; i < len(px); i += 4 {
		if px[i] != 0 {
			return true
		}
	}
	return false
}

// cover is how much of a pixel at signed distance d from an edge is inside.
func cover(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d)) }

// withDot puts the state's dot, with a thin light ring that keeps it apart
// from the logo, on a copy of base.
func withDot(base []byte, size int, i tray.Icon) []byte {
	px := append([]byte(nil), base...)
	b, g, r, ok := dotColor(i)
	if !ok {
		return px
	}
	f := float64(size)
	cx, cy, rad := f*0.74, f*0.74, f*0.24
	ring := math.Max(1, f/16)
	for y := range size {
		for x := range size {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			outer := cover(d - rad - ring)
			if outer == 0 {
				continue
			}
			inner := cover(d - rad)
			k := (y*size + x) * 4
			// The ring is white, the dot its colour; both over the logo.
			cb, cg, cr := lerp(0xFF, b, inner), lerp(0xFF, g, inner), lerp(0xFF, r, inner)
			ba := float64(px[k+3]) / 255
			px[k] = lerp(px[k], cb, outer)
			px[k+1] = lerp(px[k+1], cg, outer)
			px[k+2] = lerp(px[k+2], cr, outer)
			px[k+3] = byte(math.Round(255 * (outer + ba*(1-outer))))
		}
	}
	return px
}

func lerp(a, b byte, t float64) byte {
	return byte(math.Round(float64(a)*(1-t) + float64(b)*t))
}

// makeIcon turns BGRA rows into an HICON.
func makeIcon(px []byte, size int) uintptr {
	bi := bitmapInfoHeader{Width: int32(size), Height: -int32(size), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib := gdi("CreateDIBSection", 0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return 0
	}
	defer gdi("DeleteObject", dib)
	copy(unsafe.Slice((*byte)(bits), len(px)), px)
	mask := make([]byte, ((size+15)/16)*2*size)
	mb := gdi("CreateBitmap", uintptr(size), uintptr(size), 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if mb == 0 {
		return 0
	}
	defer gdi("DeleteObject", mb)
	info := iconInfo{Icon: 1, Mask: mb, Color: dib}
	return user("CreateIconIndirect", uintptr(unsafe.Pointer(&info)))
}

// icons are the four pictures at one size.
type icons [4]uintptr

func makeIcons(size int) icons {
	base := basePixels(size)
	var out icons
	for i := range out {
		out[i] = makeIcon(withDot(base, size, tray.Icon(i)), size)
	}
	return out
}

func (is icons) destroy() {
	for _, h := range is {
		if h != 0 {
			user("DestroyIcon", h)
		}
	}
}
