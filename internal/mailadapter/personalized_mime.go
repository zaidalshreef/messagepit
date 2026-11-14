package mailadapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"golang.org/x/text/encoding/ianaindex"
)

// ErrPersonalizedMIME indicates malformed or unsupported personalized MIME.
var ErrPersonalizedMIME = errors.New("invalid or unsupported personalized MIME")

// PersonalizeMIMEBody applies render to text and HTML parts while preserving
// attachments, other MIME sections and multipart boundaries. render must
// enforce its own aggregate expansion budget.
func PersonalizeMIMEBody(ctx context.Context, raw []byte, limit int, render func(string) (string, error)) ([]byte, error) {
	if render == nil {
		return nil, ErrPersonalizedMIME
	}
	return TransformMIMEBody(ctx, raw, limit, func(_ string, source string) (string, error) { return render(source) })
}

// TransformMIMEBody also supplies each part's media type to the renderer.
func TransformMIMEBody(ctx context.Context, raw []byte, limit int, render func(string, string) (string, error)) ([]byte, error) {
	if limit < 0 || render == nil {
		return nil, ErrPersonalizedMIME
	}
	output := &mimeOutput{limit: limit}
	parts := 0
	if err := personalizedMIMEEntity(ctx, raw, render, &parts, 0, output); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

type mimeOutput struct {
	bytes.Buffer
	limit int
}

func (output *mimeOutput) Write(data []byte) (int, error) {
	if len(data) > output.limit-output.Len() {
		return 0, storage.ErrEmailBatchTooLarge
	}
	return output.Buffer.Write(data)
}

func (output *mimeOutput) write(data []byte) error {
	_, err := output.Write(data)
	return err
}

// mimeBodyOffset finds the first empty header line without altering its bytes.
func mimeBodyOffset(raw []byte) (int, error) {
	for pos := 0; pos < len(raw); {
		end := bytes.IndexByte(raw[pos:], '\n')
		if end < 0 {
			return 0, ErrPersonalizedMIME
		}
		end += pos
		line := bytes.TrimSuffix(raw[pos:end], []byte("\r"))
		if len(line) == 0 {
			return end + 1, nil
		}
		pos = end + 1
	}
	return 0, ErrPersonalizedMIME
}

func personalizedMIMEEntity(ctx context.Context, raw []byte, render func(string, string) (string, error), parts *int, depth int, output *mimeOutput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 32 {
		return ErrPersonalizedMIME
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return ErrPersonalizedMIME
	}
	for _, name := range []string{"Content-Type", "Content-Disposition", "Content-Transfer-Encoding"} {
		if len(message.Header[name]) > 1 {
			return ErrPersonalizedMIME
		}
	}
	offset, err := mimeBodyOffset(raw)
	if err != nil {
		return err
	}
	contentType := message.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain"
	}
	mediaType, params, invalid, err := mimeparser.ParseMediaType(contentType)
	if err != nil || len(invalid) != 0 {
		return ErrPersonalizedMIME
	}
	// A nested variable container may carry private data even when it is
	// presented as an attachment. Only the validated root wrapper is allowed.
	if mediaType == "multipart/mailgun-variables" || mediaType == "multipart/mailgun-recipient-variables" {
		return ErrPersonalizedMIME
	}
	disposition := message.Header.Get("Content-Disposition")
	if disposition != "" {
		kind, options, invalid, parseErr := mimeparser.ParseMediaType(disposition)
		if parseErr != nil || len(invalid) != 0 {
			return ErrPersonalizedMIME
		}
		if kind == "attachment" || options["filename"] != "" || strings.Contains(strings.ToLower(disposition), "filename*") || kind == "inline" && message.Header.Get("Content-Id") != "" {
			return output.write(raw)
		}
	}
	if params["name"] != "" || strings.Contains(strings.ToLower(contentType), "name*") {
		return output.write(raw)
	}
	transfer := strings.ToLower(strings.TrimSpace(message.Header.Get("Content-Transfer-Encoding")))
	if strings.HasPrefix(mediaType, "multipart/") {
		if mediaType == "multipart/signed" || mediaType == "multipart/encrypted" {
			return ErrPersonalizedMIME
		}
		if transfer != "" && transfer != "7bit" && transfer != "8bit" && transfer != "binary" {
			return ErrPersonalizedMIME
		}
		if err := output.write(raw[:offset]); err != nil {
			return err
		}
		return personalizedMultipart(ctx, raw[offset:], params["boundary"], render, parts, depth+1, output)
	}
	if mediaType != "text/plain" && mediaType != "text/html" {
		return output.write(raw)
	}
	var reader io.Reader = bytes.NewReader(raw[offset:])
	switch transfer {
	case "", "7bit", "8bit", "binary":
	case "quoted-printable":
		reader = quotedprintable.NewReader(reader)
	case "base64":
		compact := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, raw[offset:])
		reader = base64.NewDecoder(base64.StdEncoding, bytes.NewReader(compact))
	default:
		return ErrPersonalizedMIME
	}
	decoded, err := io.ReadAll(io.LimitReader(reader, storage.MaxEmailBatchBytes+1))
	if err != nil || len(decoded) > storage.MaxEmailBatchBytes {
		return ErrPersonalizedMIME
	}
	charset := strings.ToLower(strings.TrimSpace(params["charset"]))
	if charset != "" && charset != "utf-8" && charset != "us-ascii" {
		encoding, lookupErr := ianaindex.MIME.Encoding(charset)
		if lookupErr != nil || encoding == nil {
			return ErrPersonalizedMIME
		}
		decoded, err = encoding.NewDecoder().Bytes(decoded)
		if err != nil || len(decoded) > storage.MaxEmailBatchBytes {
			return ErrPersonalizedMIME
		}
	}
	if !utf8.Valid(decoded) {
		return ErrPersonalizedMIME
	}
	source := string(decoded)
	rendered, err := render(mediaType, source)
	if err != nil {
		return err
	}
	if rendered == source {
		return output.write(raw)
	}
	if params == nil {
		params = make(map[string]string)
	}
	params["charset"] = "utf-8"
	header := append([]byte(nil), raw[:offset]...)
	header, err = tools.SetMessageHeader(header, "Content-Type", mime.FormatMediaType(mediaType, params))
	if err == nil {
		header, err = tools.RemoveMessageHeaders(header, []string{"Content-Transfer-Encoding"})
	}
	if err == nil {
		header, err = tools.SetMessageHeader(header, "Content-Transfer-Encoding", "base64")
	}
	if err != nil {
		return ErrPersonalizedMIME
	}
	encodedLength := base64.StdEncoding.EncodedLen(len(rendered))
	if encodedLength > 0 {
		encodedLength += 2 * ((encodedLength - 1) / 76)
	}
	if len(header) > output.limit-output.Len() || encodedLength > output.limit-output.Len()-len(header) {
		return storage.ErrEmailBatchTooLarge
	}
	if err := output.write(header); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(rendered))
	for len(encoded) > 76 {
		if err := output.write([]byte(encoded[:76] + "\r\n")); err != nil {
			return err
		}
		encoded = encoded[76:]
	}
	return output.write([]byte(encoded))
}

func personalizedMultipart(ctx context.Context, body []byte, boundary string, render func(string, string) (string, error), parts *int, depth int, output *mimeOutput) error {
	if boundary == "" || len(boundary) > 70 || strings.ContainsAny(boundary, "\r\n") {
		return ErrPersonalizedMIME
	}
	marker := []byte("--" + boundary)
	partStart := -1
	for pos := 0; pos < len(body); {
		end := bytes.IndexByte(body[pos:], '\n')
		if end < 0 {
			end = len(body)
		} else {
			end += pos + 1
		}
		line := bytes.TrimSuffix(body[pos:end], []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if bytes.HasPrefix(line, marker) {
			suffix := bytes.Trim(line[len(marker):], " \t")
			closing := bytes.Equal(suffix, []byte("--"))
			if len(suffix) == 0 || closing {
				if partStart < 0 {
					if closing {
						return ErrPersonalizedMIME
					}
					if err := output.write(body[:end]); err != nil {
						return err
					}
				} else {
					part := body[partStart:pos]
					trailer := []byte(nil)
					if bytes.HasSuffix(part, []byte("\r\n")) {
						part, trailer = part[:len(part)-2], part[len(part)-2:]
					} else if bytes.HasSuffix(part, []byte("\n")) {
						part, trailer = part[:len(part)-1], part[len(part)-1:]
					} else {
						return ErrPersonalizedMIME
					}
					*parts++
					if *parts > mimeparser.MaxParts {
						return ErrPersonalizedMIME
					}
					if err := personalizedMIMEEntity(ctx, part, render, parts, depth, output); err != nil {
						return err
					}
					if err := output.write(trailer); err != nil {
						return err
					}
					if err := output.write(body[pos:end]); err != nil {
						return err
					}
				}
				if closing {
					return output.write(body[end:])
				}
				partStart = end
			}
		}
		pos = end
	}
	return ErrPersonalizedMIME
}
