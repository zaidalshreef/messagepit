package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func TestLegacyThumbnailReturnsUsableImages(t *testing.T) {
	setupThumbnailTest(t)

	source := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.NRGBA{R: 220, G: 20, B: 20, A: 255}), image.Point{}, draw.Src)
	var pngData, jpegData, gifData, bmpData, tiffData bytes.Buffer
	if err := png.Encode(&pngData, source); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, source, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifData, source, nil); err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(&bmpData, source); err != nil {
		t.Fatal(err)
	}
	if err := tiff.Encode(&tiffData, source, nil); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, contentType string
		data              []byte
		blank             bool
	}{
		{"PNG", "image/png", pngData.Bytes(), false},
		{"JPEG", "image/jpeg", jpegData.Bytes(), false},
		{"GIF", "image/gif", gifData.Bytes(), false},
		{"BMP", "image/bmp", bmpData.Bytes(), false},
		{"TIFF placeholder", "image/tiff", tiffData.Bytes(), true},
		{"invalid image", "image/png", []byte("not an image"), true},
		{"non-image attachment", "text/plain", []byte("plain text"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := thumbnailResponse(t, tc.contentType, tc.data)
			if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/jpeg" {
				t.Fatalf("unexpected response: status=%d type=%q", response.Code, response.Header().Get("Content-Type"))
			}
			thumbnail, err := jpeg.Decode(bytes.NewReader(response.Body.Bytes()))
			if err != nil {
				t.Fatalf("response is not a complete JPEG (%d bytes): %v", response.Body.Len(), err)
			}
			if got := thumbnail.Bounds().Size(); got != image.Pt(180, 120) {
				t.Fatalf("thumbnail dimensions %v", got)
			}
			r, g, b, _ := thumbnail.At(90, 60).RGBA()
			if tc.blank && (r < 60000 || g < 60000 || b < 60000) {
				t.Fatal("unsupported attachment did not produce a white placeholder")
			}
			if !tc.blank && (r < 40000 || g > 15000 || b > 15000) {
				t.Fatal("thumbnail did not preserve the image content")
			}
		})
	}
}

func setupThumbnailTest(t *testing.T) {
	t.Helper()
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "thumbnail.db"))
	oldDatabase, oldMaxMessages, oldLogging := config.Database, config.MaxMessages, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.MaxMessages, logger.NoLogging = oldDatabase, oldMaxMessages, oldLogging
	})
	setup()
	t.Cleanup(storage.Close)
}

func thumbnailResponse(t *testing.T, contentType string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	message := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Thumbnail fixture\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n--fixture\r\nContent-Type: %s; name=fixture\r\nContent-Disposition: attachment; filename=fixture\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--fixture--\r\n", contentType, base64.StdEncoding.EncodeToString(data)))
	id, err := storage.Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := storage.ReadMessage(id)
	if err != nil || len(stored.Attachments) != 1 {
		t.Fatalf("attachment not stored: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/message/"+id+"/part/"+stored.Attachments[0].PartID+"/thumb", nil)
	response := httptest.NewRecorder()
	apiRoutes().ServeHTTP(response, req)
	return response
}

// The subprocess can be killed if a decoder loops on cyclic EXIF metadata.
func TestLegacyThumbnailHandlesCyclicEXIF(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_TEST_CYCLIC_EXIF") == "1" {
		setupThumbnailTest(t)
		response := thumbnailResponse(t, "image/jpeg", jpegWithCyclicEXIF(t))
		if response.Code != http.StatusOK {
			t.Fatalf("thumbnail status %d", response.Code)
		}
		if _, err := jpeg.Decode(bytes.NewReader(response.Body.Bytes())); err != nil {
			t.Fatalf("thumbnail is not a complete JPEG: %v", err)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLegacyThumbnailHandlesCyclicEXIF$")
	command.Env = append(os.Environ(), "MIM_DEVLAB_TEST_CYCLIC_EXIF=1", "GOMEMLIMIT=64MiB")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("thumbnail did not finish for cyclic EXIF metadata")
	}
	if err != nil {
		t.Fatalf("thumbnail subprocess failed: %v\n%s", err, output)
	}
}

func jpegWithCyclicEXIF(t *testing.T) []byte {
	t.Helper()
	var original bytes.Buffer
	if err := jpeg.Encode(&original, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	var metadata bytes.Buffer
	metadata.WriteString("Exif\x00\x00II")
	for _, value := range []any{uint16(42), uint32(8), uint16(1), uint16(0x0112), uint16(3), uint32(1), uint16(6), uint16(0), uint32(26), uint16(1), uint16(0x0112), uint16(3), uint32(1), uint16(6), uint16(0), uint32(8)} {
		if err := binary.Write(&metadata, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	var result bytes.Buffer
	result.Write(original.Bytes()[:2])
	result.Write([]byte{0xff, 0xe1})
	if err := binary.Write(&result, binary.BigEndian, uint16(metadata.Len()+2)); err != nil {
		t.Fatal(err)
	}
	result.Write(metadata.Bytes())
	result.Write(original.Bytes()[2:])
	return result.Bytes()
}
