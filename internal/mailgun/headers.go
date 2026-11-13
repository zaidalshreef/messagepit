package mailgun

import (
	"errors"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"golang.org/x/net/http/httpguts"
)

const maxCustomHeaderBytes = 16 << 10

// formHeaders preserves repeated custom fields in request order.
type formHeaders struct {
	items      []mailadapter.MIMEHeader
	bytes      int
	hasReplyTo bool
}

func (headers *formHeaders) add(field string, data []byte, filename string, allowReplyTo bool) error {
	name, ok := strings.CutPrefix(field, "h:")
	if !ok || filename != "" || !httpguts.ValidHeaderFieldName(name) || !validHeader(string(data)) {
		return errors.New("invalid custom header")
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "x-mailgun-") || mailadapter.ReservedMIMEHeader(name) && !(allowReplyTo && lower == "reply-to") {
		return errors.New("reserved custom header")
	}
	if len(name)+2+len(data) > 998 || headers.bytes+len(field)+len(data) > maxCustomHeaderBytes {
		return errors.New("custom headers too large")
	}
	if lower == "reply-to" {
		addresses, err := mail.ParseAddressList(string(data))
		if err != nil || len(addresses) == 0 || len(addresses) > maxRecipients || headers.hasReplyTo {
			return errors.New("invalid reply-to")
		}
		headers.hasReplyTo = true
	}
	headers.bytes += len(field) + len(data)
	headers.items = append(headers.items, mailadapter.MIMEHeader{Name: name, Value: string(data)})
	return nil
}
