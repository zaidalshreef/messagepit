package thumbnail

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"io"

	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	"golang.org/x/image/webp"
)

// decodeWebP validates the encoded frame dimensions as well as the canvas.
// For animation it decodes only the first frame onto a transparent canvas.
func decodeWebP(data []byte, width, height int) (image.Image, error) {
	input := bytes.NewReader(data)
	form, chunks, err := riff.NewReader(input)
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return nil, nil
	}
	var extended, animated, animationHeader bool
	for {
		kind, size, payload, err := chunks.Next()
		if err != nil {
			return nil, nil
		}
		switch kind {
		case riff.FourCC{'V', 'P', '8', 'X'}:
			if extended || size != 10 {
				return nil, nil
			}
			var header [10]byte
			if _, err := io.ReadFull(payload, header[:]); err != nil {
				return nil, nil
			}
			extended, animated = true, header[0]&2 != 0
		case riff.FourCC{'A', 'N', 'I', 'M'}:
			if !animated || animationHeader || size != 6 {
				return nil, nil
			}
			animationHeader = true
		case riff.FourCC{'A', 'N', 'M', 'F'}:
			if !animated || !animationHeader || size < 16 {
				return nil, nil
			}
			var header [16]byte
			if _, err := io.ReadFull(payload, header[:]); err != nil {
				return nil, nil
			}
			x, y := 2*uint24(header[:3]), 2*uint24(header[3:6])
			frameWidth, frameHeight := uint24(header[6:9])+1, uint24(header[9:12])+1
			if frameWidth > width || frameHeight > height || x > width-frameWidth || y > height-frameHeight {
				return nil, nil
			}
			length := int64(size) - 16
			if length > int64(input.Len()) {
				return nil, nil
			}
			// riff reads directly from input; this slice is the current frame's
			// bounded payload without copying the rest of the animation.
			start := len(data) - input.Len()
			frameData := data[start : start+int(length)]
			frame, err := decodeAnimatedWebPFrame(frameData, frameWidth, frameHeight)
			if err != nil || frame == nil {
				return nil, err
			}
			if x == 0 && y == 0 && frameWidth == width && frameHeight == height {
				return frame, nil
			}
			canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
			draw.Draw(canvas, image.Rect(x, y, x+frameWidth, y+frameHeight), frame, frame.Bounds().Min, draw.Src)
			return canvas, nil
		case riff.FourCC{'V', 'P', '8', ' '}, riff.FourCC{'V', 'P', '8', 'L'}:
			if animated || !validWebPFrameDimensions(bytes.NewReader(data), width, height) {
				return nil, nil
			}
			return webp.Decode(bytes.NewReader(data))
		}
	}
}

// decodeAnimatedWebPFrame wraps one ANMF payload as a static WebP without
// copying it, so the standard decoder can handle lossy and lossless alpha.
func decodeAnimatedWebPFrame(data []byte, width, height int) (image.Image, error) {
	if uint64(len(data))+22 > uint64(^uint32(0)) {
		return nil, nil
	}
	var header [30]byte
	copy(header[:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(uint64(len(data))+22))
	copy(header[8:16], "WEBPVP8X")
	binary.LittleEndian.PutUint32(header[16:20], 10)
	if bytes.HasPrefix(data, []byte("ALPH")) {
		header[20] = 1 << 4
	}
	putUint24(header[24:27], width-1)
	putUint24(header[27:30], height-1)
	reader := func() io.Reader { return io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(data)) }
	if !validWebPFrameDimensions(reader(), width, height) {
		return nil, nil
	}
	frame, err := webp.Decode(reader())
	if err != nil || frame == nil || frame.Bounds().Dx() != width || frame.Bounds().Dy() != height {
		return nil, err
	}
	return frame, nil
}

func uint24(data []byte) int {
	return int(data[0]) | int(data[1])<<8 | int(data[2])<<16
}

func putUint24(data []byte, value int) {
	data[0], data[1], data[2] = byte(value), byte(value>>8), byte(value>>16)
}

// staticWebP rejects animation markers anywhere in the declared RIFF payload.
func staticWebP(data []byte) bool {
	form, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return false
	}
	var extended, frame bool
	for {
		kind, size, payload, err := chunks.Next()
		if err != nil {
			return err == io.EOF && frame
		}
		switch kind {
		case riff.FourCC{'V', 'P', '8', 'X'}:
			var header [10]byte
			if extended || size != uint32(len(header)) {
				return false
			}
			if _, err := io.ReadFull(payload, header[:]); err != nil || header[0]&2 != 0 {
				return false
			}
			extended = true
		case riff.FourCC{'A', 'N', 'I', 'M'}, riff.FourCC{'A', 'N', 'M', 'F'}:
			return false
		case riff.FourCC{'V', 'P', '8', ' '}, riff.FourCC{'V', 'P', '8', 'L'}:
			if frame {
				return false
			}
			frame = true
		}
	}
}

// validWebPFrameDimensions checks the first image chunk that the decoder
// will use; VP8X canvas dimensions alone are not sufficient.
func validWebPFrameDimensions(input io.Reader, width, height int) bool {
	form, chunks, err := riff.NewReader(input)
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return false
	}
	for {
		kind, size, payload, err := chunks.Next()
		if err != nil {
			return false
		}
		switch kind {
		case riff.FourCC{'V', 'P', '8', ' '}:
			if uint64(size) > uint64(^uint(0)>>1) {
				return false
			}
			decoder := vp8.NewDecoder()
			decoder.Init(payload, int(size))
			frame, err := decoder.DecodeFrameHeader()
			return err == nil && frame.Width == width && frame.Height == height
		case riff.FourCC{'V', 'P', '8', 'L'}:
			frame, err := vp8l.DecodeConfig(payload)
			return err == nil && frame.Width == width && frame.Height == height
		}
	}
}
