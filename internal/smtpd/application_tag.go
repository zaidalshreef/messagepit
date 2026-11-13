package smtpd

import (
	"mime"
	"net/mail"
	"net/textproto"

	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpApplicationTag leaves unrepresentable values in the original message.
func smtpApplicationTag(headers mail.Header) ([]string, bool) {
	values := textproto.MIMEHeader(headers).Values("X-PM-Tag")
	if len(values) == 0 || len(values) == 1 && values[0] == "" {
		return nil, false
	}
	// Bound decoding work and avoid choosing one of several ambiguous values.
	if len(values) != 1 || len(values[0]) > 32<<10 {
		return nil, true
	}
	value, err := (&mime.WordDecoder{}).DecodeHeader(values[0])
	if err != nil || !storage.ValidEmailTag(value) {
		return nil, true
	}
	return []string{value}, false
}
