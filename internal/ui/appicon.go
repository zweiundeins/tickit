package ui

import (
	"image"
	"image/color"
	"strings"
)

// The installed app's colours (FR-160): the dark theme's --tk-bg for the
// manifest and the icons, and the light theme's for its theme-color.
// TestAppColours (internal/web) holds them to tokens.css.
const (
	AppBackground      = "#0d1116"
	AppBackgroundLight = "#f9fafc"
)

// The mark's two tones, as MarkSVG draws them.
const (
	markBody = "#3fb7c9"
	markStub = "#1f7f92"
)

// AppIconSpec is one of the installed app's icons.
type AppIconSpec struct {
	Name     string // the file under static/icons/
	Size     int    // pixels square
	Maskable bool   // the mark inside the maskable safe zone
}

// AppIcons are the icons of the manifest and the Apple touch icon, which
// cmd/tickit-icons writes to internal/web/static/icons.
var AppIcons = []AppIconSpec{
	{"icon-192.png", 192, false},
	{"icon-512.png", 512, false},
	{"maskable-192.png", 192, true},
	{"maskable-512.png", 512, true},
	{"apple-touch-icon.png", 180, false},
}

// AppIcon draws the mark on AppBackground, each of its cells a square of
// whole pixels, centred. A maskable icon keeps the mark's corners within
// the safe zone, a circle of 80% of the icon: the mark's 16 by 12 cells
// reach 10 cells from the centre, so a cell is at most a 25th of the icon.
// Others fill three quarters of the width.
func AppIcon(spec AppIconSpec) *image.NRGBA {
	size := spec.Size
	cell := size * 3 / 4 / 16
	if spec.Maskable {
		cell = size / 25
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg, body, stub := hexColour(AppBackground), hexColour(markBody), hexColour(markStub)
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 255
	}
	off := (size - 16*cell) / 2
	for y, row := range strings.Split(strings.TrimSpace(brand), "\n") {
		for x, ch := range strings.TrimSpace(row) {
			var c color.NRGBA
			switch ch {
			case '#':
				c = body
			case '+':
				c = stub
			default:
				continue
			}
			for py := off + y*cell; py < off+(y+1)*cell; py++ {
				for px := off + x*cell; px < off+(x+1)*cell; px++ {
					img.SetNRGBA(px, py, c)
				}
			}
		}
	}
	return img
}

// hexColour reads #rrggbb.
func hexColour(s string) color.NRGBA {
	v := func(i int) uint8 {
		var n uint8
		for _, c := range s[i : i+2] {
			n <<= 4
			switch {
			case c >= '0' && c <= '9':
				n |= uint8(c - '0')
			case c >= 'a' && c <= 'f':
				n |= uint8(c-'a') + 10
			}
		}
		return n
	}
	return color.NRGBA{v(1), v(3), v(5), 255}
}
