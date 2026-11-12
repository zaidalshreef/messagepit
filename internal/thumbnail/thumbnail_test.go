package thumbnail

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

// Synthetic red images generated from a browser canvas, with ICC metadata removed.
const (
	lossyWebP         = "UklGRl4AAABXRUJQVlA4WAoAAAAAAAAALwAAHwAAVlA4IEAAAABwAwCdASowACAAPjEYikOiIaEStAAgAwSzgDsAfgAAL4uqmAAA/va+B//8/M7txf1W///Z5f2eX9nl/9jyAAAA"
	losslessWebP      = "UklGRi4AAABXRUJQVlA4WAoAAAAAAAAAAwAAAwAAVlA4TA8AAAAvA8AAAAcQ/Y/+ByKi/wEA"
	lossyAlphaWebP    = "UklGRnYAAABXRUJQVlA4WAoAAAAQAAAALwAAHwAAQUxQSBAAAAABB1DAiAgACeH/eDmi/6kPVlA4IEAAAABwAwCdASowACAAPjEYikOiIaEStAAgAwSzgDsAfgAAL4uqmAAA/vcNb//8/M7txf1W///Z5f2eX9nl/9jyAAAA"
	losslessAlphaWebP = "UklGRjAAAABXRUJQVlA4WAoAAAAQAAAALwAAHwAAVlA4TBEAAAAvL8AHEAdQim6XooCBiOh/AAA="
)

func TestGenerateRejectsOversizedPNG(t *testing.T) {
	const width, height = 5000, 4001 // Just over the 20-million-pixel budget.
	var compressed bytes.Buffer
	zw, err := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	row := make([]byte, 1+width*3)
	for x := 0; x < width; x++ {
		row[1+x*3] = 220
		row[2+x*3], row[3+x*3] = 20, 20
	}
	for y := 0; y < height; y++ {
		if _, err := zw.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var input bytes.Buffer
	input.Write([]byte("\x89PNG\r\n\x1a\n"))
	var header [13]byte
	binary.BigEndian.PutUint32(header[:4], width)
	binary.BigEndian.PutUint32(header[4:8], height)
	header[8], header[9] = 8, 2 // 8-bit RGB
	writePNGChunk(&input, "IHDR", header[:])
	writePNGChunk(&input, "IDAT", compressed.Bytes())
	writePNGChunk(&input, "IEND", nil)

	output, err := Generate(input.Bytes(), 180, 120)
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := thumbnail.At(90, 60).RGBA()
	if r < 60000 || g < 60000 || b < 60000 {
		t.Fatal("oversized image did not produce a blank thumbnail")
	}
}

func writePNGChunk(output *bytes.Buffer, kind string, data []byte) {
	_ = binary.Write(output, binary.BigEndian, uint32(len(data)))
	output.WriteString(kind)
	output.Write(data)
	checksum := crc32.NewIEEE()
	_, _ = checksum.Write([]byte(kind))
	_, _ = checksum.Write(data)
	_ = binary.Write(output, binary.BigEndian, checksum.Sum32())
}

func TestGenerateUsesOnlyFirstGIFFrame(t *testing.T) {
	palette := color.Palette{color.RGBA{R: 220, G: 20, B: 20, A: 255}, color.RGBA{B: 220, A: 255}}
	first := image.NewPaletted(image.Rect(0, 0, 48, 32), palette)
	second := image.NewPaletted(first.Bounds(), palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var animation bytes.Buffer
	if err := gif.EncodeAll(&animation, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{1, 1}}); err != nil {
		t.Fatal(err)
	}
	// A malformed later frame must not prevent the first frame from rendering.
	input := animation.Bytes()[:animation.Len()-4]
	if _, err := gif.DecodeAll(bytes.NewReader(input)); err == nil {
		t.Fatal("fixture must contain a damaged later frame")
	}
	output, err := Generate(input, 180, 120)
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := thumbnail.At(90, 60).RGBA()
	if r < 40000 || g > 15000 || b > 15000 {
		t.Fatal("first animation frame was not rendered")
	}
}

func TestGenerateHandlesEmptyGIFFrame(t *testing.T) {
	// A 1x1 logical screen containing a zero-width frame and no pixel data.
	input := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff\x2c\x00\x00\x00\x00\x00\x00\x01\x00\x00\x02\x01\x2c\x00\x3b")
	decoded, err := gif.Decode(bytes.NewReader(input))
	if err != nil || !decoded.Bounds().Empty() {
		t.Fatalf("fixture should decode to an empty frame: %v", err)
	}
	output, err := Generate(input, 180, 120)
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := thumbnail.At(90, 60).RGBA()
	if r < 60000 || g < 60000 || b < 60000 {
		t.Fatal("empty frame did not produce a blank thumbnail")
	}
}

func TestGenerateUsesOnlyDefaultAPNGFrame(t *testing.T) {
	first := image.NewNRGBA(image.Rect(0, 0, 48, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			first.SetNRGBA(x, y, color.NRGBA{R: 220, G: 20, B: 20, A: 255})
		}
	}
	var static bytes.Buffer
	if err := png.Encode(&static, first); err != nil {
		t.Fatal(err)
	}
	var animation bytes.Buffer
	data := static.Bytes()
	animation.Write(data[:8])
	for pos := 8; pos+12 <= len(data); {
		size := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		kind := string(data[pos+4 : pos+8])
		chunk := data[pos+8 : pos+8+size]
		if kind == "IEND" {
			var frame [26]byte
			binary.BigEndian.PutUint32(frame[:4], 1)
			binary.BigEndian.PutUint32(frame[4:8], 48)
			binary.BigEndian.PutUint32(frame[8:12], 32)
			writePNGChunk(&animation, "fcTL", frame[:])
			writePNGChunk(&animation, "fdAT", []byte{0, 0, 0, 2, 0xff}) // Invalid compressed second frame.
		}
		writePNGChunk(&animation, kind, chunk)
		if kind == "IHDR" {
			var control [8]byte
			binary.BigEndian.PutUint32(control[:4], 2)
			writePNGChunk(&animation, "acTL", control[:])
			var frame [26]byte
			binary.BigEndian.PutUint32(frame[4:8], 48)
			binary.BigEndian.PutUint32(frame[8:12], 32)
			writePNGChunk(&animation, "fcTL", frame[:])
		}
		pos += size + 12
	}
	output, err := Generate(animation.Bytes(), 180, 120)
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := thumbnail.At(90, 60).RGBA()
	if r < 40000 || g > 15000 || b > 15000 {
		t.Fatal("default APNG frame was not rendered")
	}
}

func TestGenerateRejectsMisleadingWebPDimensions(t *testing.T) {
	for _, fixture := range []struct{ name, encoded string }{
		{"lossy", lossyWebP},
		{"lossless", losslessWebP},
		{"lossy alpha", lossyAlphaWebP},
		{"lossless alpha", losslessAlphaWebP},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			data, err := base64.StdEncoding.DecodeString(fixture.encoded)
			if err != nil {
				t.Fatal(err)
			}
			for _, spoof := range []bool{false, true} {
				input := bytes.Clone(data)
				if spoof {
					// The VP8X canvas claims 1x1 while the embedded frame is larger.
					clear(input[24:30])
				}
				wantType := "image/webp"
				if spoof {
					wantType = ""
				}
				if got := ImageContentType(input); got != wantType {
					t.Fatalf("preview image type = %q, want %q", got, wantType)
				}
				output, err := Generate(input, 180, 120)
				if err != nil {
					t.Fatal(err)
				}
				image, err := jpeg.Decode(bytes.NewReader(output))
				if err != nil {
					t.Fatal(err)
				}
				r, g, b, _ := image.At(90, 60).RGBA()
				if spoof && (r < 60000 || g < 60000 || b < 60000) {
					t.Fatalf("mismatched WebP should produce a blank thumbnail, got %d,%d,%d", r, g, b)
				}
				if !spoof && (r < 40000 || r < g+10000 || r < b+10000) {
					t.Fatalf("valid WebP content was not rendered, got %d,%d,%d", r, g, b)
				}
			}
		})
	}
}

func TestGenerateAnimatedWebPFirstFrame(t *testing.T) {
	for _, fixture := range []struct{ name, encoded string }{
		{"lossy", lossyWebP},
		{"lossless", losslessWebP},
		{"lossy alpha", lossyAlphaWebP},
		{"lossless alpha", losslessAlphaWebP},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			for _, mismatch := range []bool{false, true} {
				input := animatedWebPFixture(t, fixture.encoded, mismatch)
				if got := ImageContentType(input); got != "" {
					t.Fatalf("animated WebP preview type = %q, want unsupported", got)
				}
				output, err := Generate(input, 180, 120)
				if err != nil {
					t.Fatal(err)
				}
				thumbnail, err := jpeg.Decode(bytes.NewReader(output))
				if err != nil {
					t.Fatal(err)
				}
				r, g, b, _ := thumbnail.At(90, 60).RGBA()
				if mismatch && (r < 60000 || g < 60000 || b < 60000) {
					t.Fatalf("mismatched frame produced nonblank pixels: %d,%d,%d", r, g, b)
				}
				if !mismatch && (r < 40000 || r < g+10000 || r < b+10000) {
					t.Fatalf("first frame was not rendered: %d,%d,%d", r, g, b)
				}
			}
		})
	}
}

func TestImageContentTypeRejectsMalformedWebPAnimation(t *testing.T) {
	static, err := base64.StdEncoding.DecodeString(losslessWebP)
	if err != nil {
		t.Fatal(err)
	}
	flagged := bytes.Clone(static)
	flagged[20] |= 2 // A static frame with the animation flag set.
	var withAnimationChunk bytes.Buffer
	withAnimationChunk.Write(static)
	writeWebPChunk(&withAnimationChunk, "ANIM", make([]byte, 6))
	lateAnimation := withAnimationChunk.Bytes()
	binary.LittleEndian.PutUint32(lateAnimation[4:8], uint32(len(lateAnimation)-8))
	for _, input := range [][]byte{flagged, lateAnimation} {
		if got := ImageContentType(input); got != "" {
			t.Fatalf("malformed animated WebP preview type = %q, want unsupported", got)
		}
	}
}

func animatedWebPFixture(t testing.TB, encoded string, mismatch bool) []byte {
	t.Helper()
	static, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	frameWidth, frameHeight := uint24(static[24:27])+1, uint24(static[27:30])+1
	canvasWidth, canvasHeight := frameWidth*2, frameHeight*2
	header := bytes.Clone(static[20:30])
	header[0] |= 2
	putUint24(header[4:7], canvasWidth-1)
	putUint24(header[7:10], canvasHeight-1)
	var frame [16]byte
	putUint24(frame[:3], frameWidth/4)
	putUint24(frame[3:6], frameHeight/4)
	putUint24(frame[6:9], frameWidth-1)
	putUint24(frame[9:12], frameHeight-1)
	if mismatch {
		clear(frame[6:9])
	}
	var chunks bytes.Buffer
	writeWebPChunk(&chunks, "VP8X", header)
	writeWebPChunk(&chunks, "ANIM", make([]byte, 6))
	writeWebPChunk(&chunks, "ANMF", append(frame[:], static[30:]...))
	// The first frame must still render when a later frame is truncated.
	chunks.WriteString("ANMF\xff\x00\x00\x00")
	var result bytes.Buffer
	result.WriteString("RIFF")
	_ = binary.Write(&result, binary.LittleEndian, uint32(chunks.Len()+4))
	result.WriteString("WEBP")
	result.Write(chunks.Bytes())
	return result.Bytes()
}

func TestGenerateRejectsOutOfBoundsWebPFrame(t *testing.T) {
	input := animatedWebPFixture(t, lossyWebP, false)
	pos := bytes.Index(input, []byte("ANMF"))
	if pos < 0 {
		t.Fatal("fixture has no frame")
	}
	// Frame offsets are stored in half-pixels. Place this frame past the canvas.
	input[pos+8], input[pos+9], input[pos+10] = 0xff, 0xff, 0xff
	output, err := Generate(input, 180, 120)
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := jpeg.Decode(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := thumbnail.At(90, 60).RGBA()
	if r < 60000 || g < 60000 || b < 60000 {
		t.Fatal("out-of-bounds frame did not produce a blank thumbnail")
	}
}

func FuzzGenerateWebP(f *testing.F) {
	for _, encoded := range []string{lossyWebP, losslessWebP, lossyAlphaWebP, losslessAlphaWebP} {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add(animatedWebPFixture(f, lossyAlphaWebP, false))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 8192 {
			return
		}
		output, err := Generate(data, 180, 120)
		if err != nil {
			t.Fatal(err)
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(output))
		if err != nil || config.Width != 180 || config.Height != 120 {
			t.Fatalf("invalid thumbnail: %+v %v", config, err)
		}
	})
}

func writeWebPChunk(output *bytes.Buffer, kind string, data []byte) {
	output.WriteString(kind)
	_ = binary.Write(output, binary.LittleEndian, uint32(len(data)))
	output.Write(data)
	if len(data)%2 != 0 {
		output.WriteByte(0)
	}
}
