package server

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func TestProductBrandIcons(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := distFS.ReadFile("ui/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !bytes.Equal(read("favicon.svg"), read("messagepit.svg")) {
		t.Fatal("legacy documentation mark differs from product mark")
	}
	if !bytes.Equal(read("notification.png"), read("pwa-icon-192.png")) {
		t.Fatal("notification icon differs from install icon")
	}
	for name, size := range map[string]int{"pwa-icon-192.png": 192, "pwa-icon-512.png": 512} {
		image, err := png.Decode(bytes.NewReader(read(name)))
		if err != nil || image.Bounds().Dx() != size || image.Bounds().Dy() != size {
			t.Fatalf("invalid %s dimensions: %v", name, err)
		}
		background := color.RGBAModel.Convert(image.At(0, 0)).(color.RGBA)
		// MIM Darkest Gray #111827 (official MIM brand identity).
		if background != (color.RGBA{R: 17, G: 24, B: 39, A: 255}) {
			t.Fatalf("%s has an unexpected background", name)
		}
		colored := 0
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				pixel := color.RGBAModel.Convert(image.At(x, y)).(color.RGBA)
				if pixel.A != 255 {
					t.Fatalf("%s has a transparent mask background", name)
				}
				if pixel != background {
					colored++
					if math.Hypot(float64(x)+.5-float64(size)/2, float64(y)+.5-float64(size)/2) > float64(size)*.4 {
						t.Fatalf("%s artwork extends outside the mask-safe area", name)
					}
				}
			}
		}
		if colored < size*size/20 {
			t.Fatalf("%s has no recognizable product mark", name)
		}
	}
	icon := read("favicon.ico")
	if len(icon) < 54 || binary.LittleEndian.Uint16(icon[0:2]) != 0 || binary.LittleEndian.Uint16(icon[2:4]) != 1 || binary.LittleEndian.Uint16(icon[4:6]) != 3 {
		t.Fatal("invalid legacy favicon header")
	}
	for i, size := range []int{16, 32, 64} {
		entry := icon[6+i*16 : 22+i*16]
		length, offset := binary.LittleEndian.Uint32(entry[8:12]), binary.LittleEndian.Uint32(entry[12:16])
		if int(entry[0]) != size || int(entry[1]) != size || uint64(offset)+uint64(length) > uint64(len(icon)) {
			t.Fatal("invalid legacy favicon entry")
		}
		config, err := png.DecodeConfig(bytes.NewReader(icon[offset : offset+length]))
		if err != nil || config.Width != size || config.Height != size {
			t.Fatalf("invalid %dpx legacy favicon: %v", size, err)
		}
	}
}
