package images

import "encoding/binary"

// The work a JPEG may ask of the decoder beyond its pixels: image/jpeg
// walks every block of a component in each scan of a progressive file, and
// keeps a 256-byte block of coefficients per 8 by 8 pixels of each
// component until the last scan.
const (
	MaxScans       = 64        // libjpeg's progressive files have about 10
	MaxDecodeBytes = 256 << 20 // the memory a decode and upright may take
)

// jpegCost reads a JPEG's markers, without decoding: the bytes image/jpeg
// and upright allocate for it (orientation o), and its number of scans.
// ok is false when the markers do not say, and the decoder decides.
func jpegCost(b []byte, o int) (bytes int64, scans int, ok bool) {
	var w, h, hmax, vmax int64
	var comps [][2]int64 // each component's sampling factors
	progressive := false
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xff {
			return 0, 0, false
		}
		marker := b[i+1]
		switch {
		case marker == 0xff: // fill
			i++
			continue
		case marker == 0xd9: // end of image
			i = len(b)
			continue
		case marker >= 0xd0 && marker <= 0xd8: // RSTn and SOI carry no length
			i += 2
			continue
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 || i+2+n > len(b) {
			return 0, 0, false
		}
		seg := b[i+4 : i+2+n]
		i += 2 + n
		switch marker {
		case 0xc0, 0xc1, 0xc2: // the frames image/jpeg reads
			if len(seg) < 6 || comps != nil {
				return 0, 0, false
			}
			progressive = marker == 0xc2
			h, w = int64(binary.BigEndian.Uint16(seg[1:])), int64(binary.BigEndian.Uint16(seg[3:]))
			nc := int(seg[5])
			if len(seg) < 6+3*nc {
				return 0, 0, false
			}
			for c := range nc {
				f := seg[6+3*c+1]
				hs, vs := int64(f>>4), int64(f&0x0f)
				hmax, vmax = max(hmax, hs), max(vmax, vs)
				comps = append(comps, [2]int64{hs, vs})
			}
		case 0xda: // start of scan: its entropy-coded data runs to the next marker
			scans++
			for i+1 < len(b) && (b[i] != 0xff || b[i+1] == 0x00 || (b[i+1] >= 0xd0 && b[i+1] <= 0xd7)) {
				i++
			}
		}
	}
	if comps == nil || hmax == 0 || vmax == 0 {
		return 0, scans, false
	}
	mxx, myy := (w+8*hmax-1)/(8*hmax), (h+8*vmax-1)/(8*vmax)
	for _, c := range comps {
		blocks := mxx * myy * c[0] * c[1]
		bytes += blocks * 64 // the component's plane
		if progressive {
			bytes += blocks * 256
		}
	}
	if len(comps) == 4 {
		bytes += w * h * 4 // the CMYK image made from the planes
	}
	if o >= 2 && o <= 8 {
		bytes += 2 * w * h * 4 // upright's two RGBA copies
	}
	return bytes, scans, true
}
