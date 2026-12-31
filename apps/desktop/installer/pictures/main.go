// Command pictures draws the picture at the side of the installer: the app's icon
// on its own color, twice as large as it is shown at 100%.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"log"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The height decides how large it is shown, and that is more with the Chinese
// font. If it were wider, it would cover the text beside it.
const width, height, scale = 146, 314, 2

func main() {
	svg, err := os.ReadFile("../../assets/icon/app.svg")
	if err != nil {
		log.Fatal(err)
	}
	icon := ui.MustParseSVG(svg)
	picture := ui.Render(func() {
		ui.Current().Root().Style(s.Background(s.Hex("#f7ead0")))
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.PaddingTop(44)).Children(func() {
			ui.Box().Style(s.Size(84)).Draw(func(p *ui.Painter, r ui.Rect) { p.Image(icon, r, ui.Contain) })
		})
	}, width, height, scale)
	if err := os.WriteFile(os.Args[1], bitmap(picture), 0o644); err != nil {
		log.Fatal(err)
	}
}

// bitmap writes a BMP with 24 bits per pixel, which is what the installer reads.
func bitmap(m image.Image) []byte {
	b := m.Bounds()
	line := (b.Dx()*3 + 3) &^ 3
	var out bytes.Buffer
	out.WriteString("BM")
	size := line * b.Dy()
	for _, v := range []any{
		uint32(54 + size), uint32(0), uint32(54), // the file: its size and where the pixels begin
		uint32(40), int32(b.Dx()), int32(b.Dy()), uint16(1), uint16(24), uint32(0), uint32(size), int32(0), int32(0), uint32(0), uint32(0),
	} {
		binary.Write(&out, binary.LittleEndian, v)
	}
	for y := b.Max.Y - 1; y >= b.Min.Y; y-- { // from below
		row := make([]byte, line)
		for x := range b.Dx() {
			r, g, blue, _ := m.At(b.Min.X+x, y).RGBA()
			row[3*x], row[3*x+1], row[3*x+2] = byte(blue>>8), byte(g>>8), byte(r>>8)
		}
		out.Write(row)
	}
	return out.Bytes()
}
