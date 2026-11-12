// Adapted from Mailpit v1.33.1, Copyright Ralph Slooten, MIT license; see LICENSE.
// Package thumbnail generates fixed-size JPEG thumbnails from image data.
//
// It uses the Go standard library and golang.org/x/image for decoding and
// resizing. Animated images use only the first/default frame; unsupported
// formats, including TIFF, produce a blank thumbnail.
package thumbnail

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/coreydaley/messagepit/internal/logger"
	"golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// maxDecodedPixels is the maximum number of decoded pixels (width * height)
// allowed before thumbnail generation. This guards against compressed images
// that declare large dimensions, which would allocate large rasters in memory.
// Actual memory can be higher than 80 MB for 20 MP because of pixel formats
// and intermediate images during orientation and scaling.
const maxDecodedPixels int64 = 20_000_000

// Generate produces a JPEG thumbnail of exactly width × height pixels
// from the given image data, on a white background.
//
// If the data is not a recognised image, exceeds the pixel budget, or
// cannot be decoded, a blank white JPEG of the requested dimensions is
// returned with no error. This matches the UI expectation that the
// endpoint always returns a displayable image.
func Generate(data []byte, width, height int) ([]byte, error) {
	img, err := safeDecode(data)
	if err != nil || img == nil || img.Bounds().Empty() {
		return encodeJPEG(whiteCanvas(width, height))
	}

	img = fixOrientation(data, img)

	return encodeJPEG(resize(img, width, height))
}

// ImageContentType identifies supported raster data within the pixel budget.
// It reads image configuration only; callers must still bound encoded bytes.
func ImageContentType(data []byte) string {
	cfg, _, contentType, err := imageConfig(data)
	if err != nil {
		return ""
	}
	// A WebP canvas can advertise smaller dimensions than its image frame.
	// Only accept static WebP when the encoded frame matches the canvas.
	if contentType == "image/webp" && (!staticWebP(data) || !validWebPFrameDimensions(bytes.NewReader(data), cfg.Width, cfg.Height)) {
		return ""
	}
	return contentType
}

func imageConfig(data []byte) (image.Config, func(io.Reader) (image.Image, error), string, error) {
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	var contentType string
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		config, decode, contentType = jpeg.DecodeConfig, jpeg.Decode, "image/jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		config, decode, contentType = png.DecodeConfig, png.Decode, "image/png"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		config, decode, contentType = gif.DecodeConfig, gif.Decode, "image/gif"
	case bytes.HasPrefix(data, []byte("BM")):
		config, decode, contentType = bmp.DecodeConfig, bmp.Decode, "image/bmp"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		config, contentType = webp.DecodeConfig, "image/webp"
	default:
		return image.Config{}, nil, "", nil
	}

	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, nil, "", err
	}

	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxDecodedPixels/int64(cfg.Height) {
		logger.Log().Warnf("[image] rejected oversized image dimensions %dx%d (exceeds %d pixel limit)", cfg.Width, cfg.Height, maxDecodedPixels)
		return image.Config{}, nil, "", nil
	}
	return cfg, decode, contentType, nil
}

// safeDecode decodes a single image frame after checking its dimensions.
func safeDecode(data []byte) (image.Image, error) {
	cfg, decode, contentType, err := imageConfig(data)
	if err != nil || contentType == "" {
		return nil, err
	}
	if contentType == "image/webp" {
		return decodeWebP(data, cfg.Width, cfg.Height)
	}

	return decode(bytes.NewReader(data))
}

// resize returns an image of exactly dstW × dstH containing src.
// Sources at least as large as the target on both axes are scaled to
// cover and centre-cropped. Smaller sources are scaled down to fit
// (never upscaled) and centred on a white background.
func resize(src image.Image, dstW, dstH int) image.Image {
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()

	if srcW >= dstW && srcH >= dstH {
		return cover(src, dstW, dstH)
	}
	return fit(src, dstW, dstH)
}

// cover scales src to fill dstW × dstH and centre-crops the excess.
func cover(src image.Image, dstW, dstH int) image.Image {
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()

	scaleW := float64(dstW) / float64(srcW)
	scaleH := float64(dstH) / float64(srcH)
	scale := scaleW
	if scaleH > scaleW {
		scale = scaleH
	}

	newW := int(float64(srcW)*scale + 0.5)
	newH := int(float64(srcH)*scale + 0.5)

	tmp := image.NewRGBA(image.Rect(0, 0, newW, newH))
	xdraw.ApproxBiLinear.Scale(tmp, tmp.Bounds(), src, src.Bounds(), xdraw.Src, nil)

	dst := whiteCanvas(dstW, dstH)
	draw.Draw(dst, dst.Bounds(), tmp, image.Pt((newW-dstW)/2, (newH-dstH)/2), draw.Over)
	return dst
}

// fit scales src down to fit within dstW × dstH (never upscales) and
// places the result centred on a white dstW × dstH canvas.
func fit(src image.Image, dstW, dstH int) image.Image {
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()

	scaleW := float64(dstW) / float64(srcW)
	scaleH := float64(dstH) / float64(srcH)
	scale := scaleW
	if scaleH < scaleW {
		scale = scaleH
	}
	if scale > 1 {
		scale = 1
	}

	newW := int(float64(srcW)*scale + 0.5)
	newH := int(float64(srcH)*scale + 0.5)
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	dst := whiteCanvas(dstW, dstH)
	target := image.Rect((dstW-newW)/2, (dstH-newH)/2, (dstW-newW)/2+newW, (dstH-newH)/2+newH)
	if scale == 1 {
		draw.Draw(dst, target, src, src.Bounds().Min, draw.Over)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, target, src, src.Bounds(), xdraw.Over, nil)
	}
	return dst
}

func whiteCanvas(w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	return dst
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
