package mailadapter

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"net/mail"
	"strings"
	"time"

	"github.com/lithammer/shortuuid/v4"
)

// MIMEFile is a validated attachment or inline file.
type MIMEFile struct {
	Filename, ContentType, ContentID string
	Inline                           bool
	Data                             []byte
}

// MIMEHeader is a validated, non-reserved message header.
type MIMEHeader struct{ Name, Value string }

// ReservedMIMEHeader identifies fields owned by the envelope or MIME builder.
func ReservedMIMEHeader(name string) bool {
	switch strings.ToLower(name) {
	case "from", "to", "cc", "bcc", "resent-from", "resent-to", "resent-cc", "resent-bcc", "reply-to", "subject", "date", "message-id", "mime-version", "content-type", "content-transfer-encoding", "content-disposition", "content-id", "received", "return-path", "dkim-signature", "x-messagepit-correlation-id":
		return true
	default:
		return false
	}
}

// MIMEMessage is the provider-independent content needed for a captured email.
// The caller validates addresses, header values and attachment metadata.
type MIMEMessage struct {
	From                *mail.Address
	To, Cc, ReplyTo     []*mail.Address
	MessageID           string
	Subject             string
	Text, AMPHTML, HTML string
	Headers             []MIMEHeader
	Files               []MIMEFile
}

// BuildMIME assembles validated message content without a Bcc header.
func BuildMIME(msg MIMEMessage) []byte {
	var body bytes.Buffer
	fmt.Fprintf(&body, "Date: %s\r\nMessage-ID: <%s>\r\n", time.Now().UTC().Format(time.RFC1123Z), msg.MessageID)
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\n", msg.From.String(), formatAddresses(msg.To))
	if len(msg.Cc) > 0 {
		fmt.Fprintf(&body, "Cc: %s\r\n", formatAddresses(msg.Cc))
	}
	if len(msg.ReplyTo) > 0 {
		fmt.Fprintf(&body, "Reply-To: %s\r\n", formatAddresses(msg.ReplyTo))
	}
	fmt.Fprintf(&body, "Subject: %s\r\nMIME-Version: 1.0\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	for _, header := range msg.Headers {
		fmt.Fprintf(&body, "%s: %s\r\n", header.Name, header.Value)
	}
	var parts [][]byte
	// An AMP alternative needs a non-AMP fallback even when none was supplied.
	if msg.Text != "" || msg.AMPHTML != "" && msg.HTML == "" {
		parts = append(parts, mimePart("text/plain; charset=utf-8", "", "", []byte(msg.Text)))
	}
	if msg.AMPHTML != "" {
		parts = append(parts, mimePart("text/x-amp-html; charset=utf-8", "", "", []byte(msg.AMPHTML)))
	}
	if msg.HTML != "" {
		parts = append(parts, mimePart("text/html; charset=utf-8", "", "", []byte(msg.HTML)))
	}
	if len(parts) == 0 {
		parts = append(parts, mimePart("text/plain; charset=utf-8", "", "", nil))
	}
	content := parts[0]
	if len(parts) > 1 {
		content = multipartBody("alternative", parts)
	}
	if len(msg.Files) > 0 {
		parts = [][]byte{content}
		for _, file := range msg.Files {
			disposition := "attachment"
			if file.Inline {
				disposition = "inline"
			}
			parts = append(parts, mimePart(file.ContentType, mime.FormatMediaType(disposition, map[string]string{"filename": file.Filename}), file.ContentID, file.Data))
		}
		content = multipartBody("mixed", parts)
	}
	body.Write(content)
	return body.Bytes()
}

func formatAddresses(addresses []*mail.Address) string {
	formatted := make([]string, len(addresses))
	for i, address := range addresses {
		formatted[i] = address.String()
	}
	return strings.Join(formatted, ", ")
}

func mimePart(contentType, disposition, contentID string, data []byte) []byte {
	var body bytes.Buffer
	fmt.Fprintf(&body, "Content-Type: %s\r\n", contentType)
	if disposition != "" {
		fmt.Fprintf(&body, "Content-Disposition: %s\r\n", disposition)
	}
	if contentID != "" {
		fmt.Fprintf(&body, "Content-ID: <%s>\r\n", contentID)
	}
	body.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")
	return body.Bytes()
}

func multipartBody(kind string, parts [][]byte) []byte {
	boundary := "MP" + shortuuid.New()
	var body bytes.Buffer
	fmt.Fprintf(&body, "Content-Type: multipart/%s; boundary=%q\r\n\r\n", kind, boundary)
	for _, part := range parts {
		fmt.Fprintf(&body, "--%s\r\n", boundary)
		body.Write(part)
	}
	fmt.Fprintf(&body, "--%s--\r\n", boundary)
	return body.Bytes()
}
