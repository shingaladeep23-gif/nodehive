//go:build ignore

// genicon draws the NodeHive mark (a white "N" on a blue→violet gradient,
// rounded square) and writes a multi-size Windows .ico. Pure stdlib; PNG-encoded
// entries (valid for Vista+). Run: go run dev/icon/genicon.go <out.ico>
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func lerp(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }

// draw renders the mark at size s.
func draw(s int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, s, s))
	f := float64(s)
	r := 0.22 * f // corner radius
	// gradient endpoints
	c0 := color.RGBA{0x4f, 0x8c, 0xff, 0xff}
	c1 := color.RGBA{0x7b, 0x5c, 0xff, 0xff}

	m := 0.28 * f    // N margins
	t := 0.115 * f   // stroke thickness
	inner := f - 2*m // N inner span
	for y := 0; y < s; y++ {
		for x := 0; x < s; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			// rounded-rect alpha (transparent outside the corner arcs)
			if a := roundedAlpha(fx, fy, f, r); a == 0 {
				continue
			}
			// diagonal gradient background
			tg := (fx + fy) / (2 * f)
			bg := color.RGBA{lerp(c0.R, c1.R, tg), lerp(c0.G, c1.G, tg), lerp(c0.B, c1.B, tg), 0xff}

			white := false
			// left & right vertical bars
			if fy >= m && fy <= f-m {
				if fx >= m && fx <= m+t {
					white = true
				}
				if fx >= f-m-t && fx <= f-m {
					white = true
				}
				// diagonal bar: x tracks y from top-left to bottom-right
				cx := m + (fy-m)/inner*inner
				if math.Abs(fx-cx) <= t*0.72 {
					white = true
				}
			}
			px := bg
			if white {
				px = color.RGBA{0xff, 0xff, 0xff, 0xff}
			}
			// apply edge alpha for anti-aliased corners
			if a := roundedAlpha(fx, fy, f, r); a < 255 {
				px.A = a
			}
			img.SetRGBA(x, y, px)
		}
	}
	return img
}

// roundedAlpha returns 0 outside the rounded square, 255 inside, with a 1px
// anti-aliased edge in the corners.
func roundedAlpha(x, y, size, r float64) uint8 {
	// distance outside the rounded rect (0 inside)
	dx := math.Max(math.Max(r-x, x-(size-r)), 0)
	dy := math.Max(math.Max(r-y, y-(size-r)), 0)
	if dx == 0 || dy == 0 {
		return 255 // straight edges / interior
	}
	d := math.Hypot(dx, dy)
	if d <= r-1 {
		return 255
	}
	if d >= r {
		return 0
	}
	return uint8((r - d) * 255)
}

func main() {
	out := "icon.ico"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	sizes := []int{256, 64, 48, 32, 16}

	var pngs [][]byte
	for _, s := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, draw(s)); err != nil {
			panic(err)
		}
		pngs = append(pngs, buf.Bytes())
	}

	var ico bytes.Buffer
	// ICONDIR
	binary.Write(&ico, binary.LittleEndian, uint16(0)) // reserved
	binary.Write(&ico, binary.LittleEndian, uint16(1)) // type: icon
	binary.Write(&ico, binary.LittleEndian, uint16(len(sizes)))
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		wb := byte(s)
		if s >= 256 {
			wb = 0
		}
		ico.WriteByte(wb)                                             // width
		ico.WriteByte(wb)                                             // height
		ico.WriteByte(0)                                              // color count
		ico.WriteByte(0)                                              // reserved
		binary.Write(&ico, binary.LittleEndian, uint16(1))            // planes
		binary.Write(&ico, binary.LittleEndian, uint16(32))           // bit count
		binary.Write(&ico, binary.LittleEndian, uint32(len(pngs[i]))) // bytes in res
		binary.Write(&ico, binary.LittleEndian, uint32(offset))       // offset
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		ico.Write(p)
	}
	if err := os.WriteFile(out, ico.Bytes(), 0o644); err != nil {
		panic(err)
	}
	println("wrote", out, ico.Len(), "bytes")
}
