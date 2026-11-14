package sendgrid

import (
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
)

var (
	errMailSendBodyTooLarge = errors.New("expanded request body too large")
	errMailSendEncoding     = errors.New("unsupported content encoding")
)

// Limit the decoded body separately from the wire body so compression cannot
// bypass the same request-size limit applied to ordinary JSON.
func readMailSendBody(r *http.Request) ([]byte, error) {
	encodings := r.Header.Values("Content-Encoding")
	if len(encodings) == 0 {
		return io.ReadAll(r.Body)
	}
	if len(encodings) != 1 {
		return nil, errMailSendEncoding
	}
	encoding := strings.TrimSpace(encodings[0])
	if encoding == "" || strings.EqualFold(encoding, "identity") {
		return io.ReadAll(r.Body)
	}
	if !strings.EqualFold(encoding, "gzip") {
		return nil, errMailSendEncoding
	}
	reader, err := gzip.NewReader(r.Body)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	body, err := io.ReadAll(io.LimitReader(reader, mailadapter.MaxRequestBodyBytes+1))
	if len(body) > mailadapter.MaxRequestBodyBytes {
		return nil, errMailSendBodyTooLarge
	}
	return body, err
}
