// Package inboundemail builds simulated incoming-email webhook payloads.
package inboundemail

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/google/uuid"
	"github.com/jhillyerd/enmime/v2"
	"github.com/kvannotten/mailstrip"
)

const (
	// MaxRawBytes bounds the original MIME message, including attachments.
	MaxRawBytes = 35 << 20
	// MaxPayloadBytes bounds the encoded JSON sent to the receiver.
	MaxPayloadBytes = 48 << 20
	// Reply parsing is best effort and separately bounded from message capture.
	maxReplyBytes = 256 << 10
	maxReplyLines = 10000
)

// PayloadVersion freezes the transformation used by an already queued callback.
type PayloadVersion int

const (
	LegacyPayload PayloadVersion = iota
	ReplyPayload
	CurrentPayload = ReplyPayload
)

func ValidPayloadVersion(version PayloadVersion) bool {
	return version == LegacyPayload || version == ReplyPayload
}

var (
	ErrInvalid  = errors.New("invalid incoming email")
	ErrTooLarge = errors.New("incoming email exceeds the size limit")
)

type address struct {
	Email       string
	Name        string
	MailboxHash string
}

type header struct {
	Name  string
	Value string
}

type attachment struct {
	Name          string
	Content       string
	ContentType   string
	ContentLength int
	ContentID     string
}

type message struct {
	FromName          string
	MessageStream     string
	From              string
	FromFull          address
	To                string
	ToFull            []address
	Cc                string
	CcFull            []address
	Bcc               string
	BccFull           []address
	OriginalRecipient string
	Subject           string
	MessageID         string
	ReplyTo           string
	MailboxHash       string
	Date              string
	TextBody          string
	HtmlBody          string
	StrippedTextReply string
	Tag               string
	Headers           []header
	Attachments       []attachment
}

// ValidRecipient requires one explicit address without a display name.
func ValidRecipient(value string) bool {
	if value == "" || len(value) > 320 || !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	parsed, err := mail.ParseAddress(value)
	return err == nil && parsed.Name == "" && parsed.Address == value
}

func mailboxHash(value string) string {
	local, _, ok := strings.Cut(value, "@")
	if !ok {
		return ""
	}
	_, hash, _ := strings.Cut(local, "+")
	return hash
}

func fullAddress(value *mail.Address) address {
	return address{Email: value.Address, Name: value.Name, MailboxHash: mailboxHash(value.Address)}
}

func addressList(env *enmime.Envelope, name string) ([]address, error) {
	result := []address{}
	if env.GetHeader(name) == "" {
		return result, nil
	}
	values, err := env.AddressList(name)
	if err != nil || len(values) == 0 {
		return nil, ErrInvalid
	}
	for _, value := range values {
		if value == nil || value.Address == "" {
			return nil, ErrInvalid
		}
		result = append(result, fullAddress(value))
	}
	return result, nil
}

// decodeAttachment removes MIME transport encoding without changing its charset.
func decodeAttachment(part *enmime.Part) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(part.Header.Get("Content-Transfer-Encoding"))) {
	case "", "7bit", "8bit", "binary":
		return part.Content, nil
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, part.Content)
		encoding := base64.StdEncoding.Strict()
		if len(clean)%4 != 0 {
			encoding = base64.RawStdEncoding.Strict()
		}
		decoded := make([]byte, encoding.DecodedLen(len(clean)))
		n, err := encoding.Decode(decoded, clean)
		if err != nil {
			return nil, ErrInvalid
		}
		return decoded[:n], nil
	case "quoted-printable":
		decoded, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(part.Content)))
		if err != nil {
			return nil, ErrInvalid
		}
		return decoded, nil
	default:
		return nil, ErrInvalid
	}
}

// Build turns a captured MIME message into a stable parsed incoming event.
// Callers must limit concurrent builds before loading captured message data.
func Build(raw []byte, recipient, eventID string) ([]byte, error) {
	return BuildVersion(raw, recipient, eventID, CurrentPayload)
}

// BuildVersion preserves the payload of events queued by older versions.
func BuildVersion(raw []byte, recipient, eventID string, version PayloadVersion) ([]byte, error) {
	if !ValidPayloadVersion(version) {
		return nil, ErrInvalid
	}
	if len(raw) > MaxRawBytes {
		return nil, ErrTooLarge
	}
	id, err := uuid.Parse(eventID)
	if !ValidRecipient(recipient) || err != nil || id.String() != eventID {
		return nil, ErrInvalid
	}
	env, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalid
	}
	textIsGenerated := false
	for _, problem := range env.Errors {
		if problem != nil && problem.Severe {
			return nil, ErrInvalid
		}
		if problem != nil && problem.Name == enmime.ErrorPlainTextFromHTML {
			textIsGenerated = true
		}
	}
	from, err := addressList(env, "From")
	if err != nil || len(from) != 1 {
		return nil, ErrInvalid
	}
	to, err := addressList(env, "To")
	if err != nil {
		return nil, err
	}
	cc, err := addressList(env, "Cc")
	if err != nil {
		return nil, err
	}
	bcc, err := addressList(env, "Bcc")
	if err != nil {
		return nil, err
	}
	out := message{
		FromName: from[0].Name, MessageStream: "inbound", From: from[0].Email, FromFull: from[0],
		To: env.GetHeader("To"), ToFull: to, Cc: env.GetHeader("Cc"), CcFull: cc,
		Bcc: env.GetHeader("Bcc"), BccFull: bcc, OriginalRecipient: recipient,
		Subject: env.GetHeader("Subject"), MessageID: eventID, ReplyTo: env.GetHeader("Reply-To"),
		MailboxHash: mailboxHash(recipient), Date: env.GetHeader("Date"), TextBody: env.Text,
		HtmlBody: env.HTML, Headers: []header{}, Attachments: []attachment{},
	}
	if version == ReplyPayload && !textIsGenerated && (env.GetHeader("In-Reply-To") != "" || env.GetHeader("References") != "") && len(env.Text) <= maxReplyBytes && strings.Count(env.Text, "\n") <= maxReplyLines {
		out.StrippedTextReply = mailstrip.Parse(env.Text).String()
	}
	keys := env.GetHeaderKeys()
	sort.Strings(keys)
	for _, key := range keys {
		for _, value := range env.GetHeaderValues(key) {
			out.Headers = append(out.Headers, header{Name: key, Value: value})
		}
	}
	if len(env.Inlines)+len(env.OtherParts)+len(env.Attachments) == 0 {
		return encodeMessage(out)
	}
	rawEnvelope, err := mimeparser.NewRawContent().ReadEnvelope(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalid
	}
	for _, problem := range rawEnvelope.Errors {
		if problem != nil && problem.Severe {
			return nil, ErrInvalid
		}
	}
	appendParts := func(parts []*enmime.Part, namedOnly bool) error {
		for _, part := range parts {
			if part == nil || namedOnly && part.FileName == "" && part.ContentID == "" {
				continue
			}
			content, err := decodeAttachment(part)
			if err != nil {
				return err
			}
			mediaType, parameters := part.ContentType, map[string]string{}
			if value := part.Header.Get("Content-Type"); value != "" {
				var err error
				mediaType, parameters, _, err = mimeparser.ParseMediaType(value)
				if err != nil {
					return ErrInvalid
				}
			}
			contentType := mime.FormatMediaType(mediaType, parameters)
			if contentType == "" {
				return ErrInvalid
			}
			out.Attachments = append(out.Attachments, attachment{
				Name: part.FileName, Content: base64.StdEncoding.EncodeToString(content),
				ContentType: contentType, ContentLength: len(content), ContentID: part.ContentID,
			})
		}
		return nil
	}
	if err := appendParts(rawEnvelope.Inlines, true); err != nil {
		return nil, err
	}
	if err := appendParts(rawEnvelope.OtherParts, true); err != nil {
		return nil, err
	}
	if err := appendParts(rawEnvelope.Attachments, false); err != nil {
		return nil, err
	}
	return encodeMessage(out)
}

func encodeMessage(out message) ([]byte, error) {
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(encoded) > MaxPayloadBytes {
		return nil, ErrTooLarge
	}
	return encoded, nil
}
