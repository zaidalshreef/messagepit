package thumbnail

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func pngWithExif(t testing.TB, source image.Image, exif []byte) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := png.Encode(&raw, source); err != nil {
		t.Fatal(err)
	}
	data := raw.Bytes()
	var output bytes.Buffer
	output.Write(data[:33]) // signature and IHDR
	writePNGChunk(&output, "eXIf", exif)
	output.Write(data[33:])
	return output.Bytes()
}

func TestPNGExifOrientation(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for orientation := uint16(1); orientation <= 8; orientation++ {
			data := pngWithExif(t, image.NewRGBA(image.Rect(0, 0, 2, 3)), tiffBlock(order, orientation, 0))
			if got := readOrientation(data); got != int(orientation) {
				t.Fatalf("orientation %d: %d", orientation, got)
			}
		}
	}
	source := image.NewNRGBA(image.Rect(0, 0, 30, 20))
	for y := range 20 {
		for x := range 30 {
			if y < 10 {
				source.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			} else {
				source.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
			}
		}
	}
	data := pngWithExif(t, source, tiffBlock(binary.LittleEndian, 6, 0))
	output, err := Generate(data, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	result, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	lr, _, lb, _ := result.At(3, 15).RGBA()
	rr, _, rb, _ := result.At(16, 15).RGBA()
	if lb <= lr || rr <= rb {
		t.Fatal("PNG thumbnail was not rotated")
	}
}

func TestPNGExifMalformedAndBounded(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			source.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	valid := pngWithExif(t, source, tiffBlock(binary.LittleEndian, 6, 0))
	brokenCRC := append([]byte(nil), valid...)
	brokenCRC[41] ^= 1
	oversized := pngWithExif(t, image.NewRGBA(image.Rect(0, 0, 2, 2)), make([]byte, 65536))
	badLength := append([]byte(nil), valid[:41]...)
	for i := 33; i < 37; i++ {
		badLength[i] = 0xff
	}
	for name, data := range map[string][]byte{
		"corrupt checksum": brokenCRC, "oversized metadata": oversized, "truncated length": badLength,
		"truncated tiff": pngWithExif(t, image.NewRGBA(image.Rect(0, 0, 2, 2)), []byte("II")),
	} {
		if got := readOrientation(data); got != 0 {
			t.Fatalf("%s: got %d", name, got)
		}
	}
	output, err := Generate(brokenCRC, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	result, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := result.At(0, 0).RGBA()
	if r < 60000 || g < 60000 || b < 60000 {
		t.Fatal("invalid PNG did not produce the blank placeholder")
	}
}

func TestPNGExifPlacementAndChunkLimit(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var late bytes.Buffer
	late.Write(raw.Bytes()[:raw.Len()-12]) // Insert immediately before IEND.
	writePNGChunk(&late, "eXIf", tiffBlock(binary.BigEndian, 8, 0))
	late.Write(raw.Bytes()[raw.Len()-12:])
	if got := readOrientation(late.Bytes()); got != 8 {
		t.Fatalf("metadata after image data: %d", got)
	}
	var duplicate bytes.Buffer
	duplicate.Write(raw.Bytes()[:33])
	writePNGChunk(&duplicate, "eXIf", []byte("invalid"))
	writePNGChunk(&duplicate, "eXIf", tiffBlock(binary.LittleEndian, 6, 0))
	duplicate.Write(raw.Bytes()[33:])
	if got := readOrientation(duplicate.Bytes()); got != 0 {
		t.Fatalf("ambiguous metadata fell through: %d", got)
	}
	var many bytes.Buffer
	many.Write(raw.Bytes()[:33])
	for range 4096 {
		writePNGChunk(&many, "tEXt", nil)
	}
	writePNGChunk(&many, "eXIf", tiffBlock(binary.LittleEndian, 6, 0))
	many.Write(raw.Bytes()[33:])
	if got := readOrientation(many.Bytes()); got != 0 {
		t.Fatalf("metadata beyond the chunk bound was read: %d", got)
	}
}
