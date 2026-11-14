package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"sort"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

const maxRecipientVariablesBytes = 1 << 20

var errRecipientVariables = errors.New("invalid recipient variables")

type recipientVariables struct {
	address string
	values  map[string]string
}

func parseRecipientVariables(ctx context.Context, raw []byte) (map[string]recipientVariables, error) {
	if qa.ValidateStrictJSON(ctx, raw, maxRecipientVariablesBytes) != nil {
		return nil, errRecipientVariables
	}
	var input map[string]map[string]json.RawMessage
	if json.Unmarshal(raw, &input) != nil || input == nil || len(input) > maxRecipients {
		return nil, errRecipientVariables
	}
	result := make(map[string]recipientVariables, len(input))
	for address, fields := range input {
		parsed, err := mail.ParseAddress(address)
		if err != nil || parsed.Name != "" || strings.TrimSpace(address) != address || strings.HasPrefix(address, "<") || !validHeader(address) || fields == nil {
			return nil, errRecipientVariables
		}
		key := mailaddress.Key(parsed.Address)
		if _, exists := result[key]; exists {
			return nil, errRecipientVariables
		}
		values := make(map[string]string, len(fields))
		for name, rawValue := range fields {
			if name == "" || len(name) > 256 || strings.Contains(name, "%") || !validHeader(name) {
				return nil, errRecipientVariables
			}
			rawValue = bytes.TrimSpace(rawValue)
			if len(rawValue) == 0 {
				return nil, errRecipientVariables
			}
			var value string
			switch rawValue[0] {
			case '"':
				if json.Unmarshal(rawValue, &value) != nil {
					return nil, errRecipientVariables
				}
			case 'n':
				value = ""
			default:
				var compact bytes.Buffer
				if json.Compact(&compact, rawValue) != nil {
					return nil, errRecipientVariables
				}
				value = compact.String()
			}
			values[name] = value
		}
		result[key] = recipientVariables{address: address, values: values}
	}
	return result, nil
}

// Some clients put the recipient marker in To and provide addresses in the map.
func expandRecipientAddressField(fields map[string][]string, recipients map[string]recipientVariables) error {
	for _, value := range fields["to"] {
		if strings.TrimSpace(value) != "%recipient%" {
			continue
		}
		if len(fields["to"]) != 1 || len(recipients) == 0 {
			return errRecipientVariables
		}
		keys := make([]string, 0, len(recipients))
		for key := range recipients {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		fields["to"] = make([]string, 0, len(keys))
		for _, key := range keys {
			fields["to"] = append(fields["to"], recipients[key].address)
		}
		break
	}
	return nil
}

// Expand once and charge the result against the request's shared work budget.
func expandRecipientText(source string, address *mail.Address, values map[string]string, remaining *int) (string, error) {
	return expandRecipientTextWith(source, address, values, remaining, nil)
}

func expandRecipientTextWith(source string, address *mail.Address, values map[string]string, remaining *int, format func(string) string) (string, error) {
	var result strings.Builder
	write := func(value string) error {
		if len(value) > *remaining-result.Len() {
			return storage.ErrEmailBatchTooLarge
		}
		result.WriteString(value)
		return nil
	}
	for len(source) > 0 {
		start := strings.Index(source, "%recipient")
		if start < 0 {
			if err := write(source); err != nil {
				return "", err
			}
			break
		}
		if err := write(source[:start]); err != nil {
			return "", err
		}
		source = source[start:]
		var value string
		var length int
		switch {
		case strings.HasPrefix(source, "%recipient%"):
			value, length = address.String(), len("%recipient%")
		case strings.HasPrefix(source, "%recipient_email%"):
			value, length = address.Address, len("%recipient_email%")
		case strings.HasPrefix(source, "%recipient_name%"):
			value, length = address.Name, len("%recipient_name%")
		case strings.HasPrefix(source, "%recipient."):
			end := strings.IndexByte(source[len("%recipient."):], '%')
			if end < 0 {
				return "", errRecipientVariables
			}
			end += len("%recipient.")
			var ok bool
			value, ok = values[source[len("%recipient."):end]]
			if !ok {
				return "", errRecipientVariables
			}
			length = end + 1
		default:
			if err := write("%"); err != nil {
				return "", err
			}
			source = source[1:]
			continue
		}
		if format != nil {
			value = format(value)
		}
		if err := write(value); err != nil {
			return "", err
		}
		source = source[length:]
	}
	*remaining -= result.Len()
	return result.String(), nil
}

func personalizeMessage(source *message, address *mail.Address, values map[string]string, remaining *int) (*message, error) {
	item := *source
	var err error
	to := *address
	to.Name, err = expandRecipientText(to.Name, address, values, remaining)
	if err != nil {
		return nil, err
	}
	if !validHeader(to.Name) {
		return nil, errRecipientVariables
	}
	item.to = []*mail.Address{&to}
	item.from, err = personalizeAddress(source.from, address, values, remaining)
	if err != nil {
		return nil, err
	}
	for _, group := range []struct {
		source []*mail.Address
		target *[]*mail.Address
	}{{source.cc, &item.cc}, {source.bcc, &item.bcc}, {source.replyTo, &item.replyTo}} {
		*group.target = make([]*mail.Address, 0, len(group.source))
		for _, original := range group.source {
			personalized, err := personalizeAddress(original, address, values, remaining)
			if err != nil {
				return nil, err
			}
			*group.target = append(*group.target, personalized)
		}
	}
	for _, field := range []*string{&item.subject, &item.text, &item.ampHTML, &item.html} {
		*field, err = expandRecipientText(*field, address, values, remaining)
		if err != nil {
			return nil, err
		}
	}
	if item.subject == "" || len(item.subject) > 4096 || !validHeader(item.subject) || strings.TrimSpace(item.subject) == "" {
		return nil, errRecipientVariables
	}
	if item.generateText && item.text == "" && item.html != "" {
		item.text, err = templatePlainText(item.html)
		if err != nil {
			return nil, errRecipientVariables
		}
		if len(item.text) > *remaining {
			return nil, storage.ErrEmailBatchTooLarge
		}
		*remaining -= len(item.text)
	}
	if item.template != "" && len(item.subject)+len(item.text)+len(item.ampHTML)+len(item.html) > mailtemplate.MaxOutputBytes {
		return nil, errRecipientVariables
	}
	item.variables = make(map[string]string, len(source.variables))
	for name, value := range source.variables {
		item.variables[name], err = expandRecipientText(value, address, values, remaining)
		if err != nil {
			return nil, err
		}
	}
	item.variablesHeader, err = encodeVariableHeader(item.variables)
	if err != nil {
		return nil, errRecipientVariables
	}
	var headers formHeaders
	for _, header := range source.headers {
		value, err := expandRecipientText(header.Value, address, values, remaining)
		if err != nil {
			return nil, err
		}
		if err := headers.add("h:"+header.Name, []byte(value), "", false); err != nil {
			return nil, errRecipientVariables
		}
	}
	item.headers = headers.items
	return &item, nil
}

func personalizeAddress(original, recipient *mail.Address, values map[string]string, remaining *int) (*mail.Address, error) {
	name, err := expandRecipientText(original.Name, recipient, values, remaining)
	if err != nil {
		return nil, err
	}
	address, err := expandRecipientText(original.Address, recipient, values, remaining)
	if err != nil {
		return nil, err
	}
	if !validHeader(name) || !validHeader(address) {
		return nil, errRecipientVariables
	}
	parsed, err := mail.ParseAddress((&mail.Address{Address: address}).String())
	if err != nil || parsed.Name != "" || parsed.Address != address {
		return nil, errRecipientVariables
	}
	return &mail.Address{Name: name, Address: address}, nil
}

func buildMessageCapture(msg *message, correlation, messageID, domain string) storage.EmailCapture {
	blind := make([]mail.Address, len(msg.bcc))
	for i, address := range msg.bcc {
		blind[i] = *address
	}
	headers := append([]mailadapter.MIMEHeader(nil), msg.headers...)
	if correlation != "" {
		headers = append(headers, mailadapter.MIMEHeader{Name: storage.CorrelationHeader, Value: correlation})
	}
	if msg.variablesHeader != "" {
		headers = append(headers, mailadapter.MIMEHeader{Name: "X-Mailgun-Variables", Value: msg.variablesHeader})
	}
	body := mailadapter.BuildMIME(mailadapter.MIMEMessage{From: msg.from, To: msg.to, Cc: msg.cc, ReplyTo: msg.replyTo,
		MessageID: messageID, Subject: msg.subject, Text: msg.text, AMPHTML: msg.ampHTML, HTML: msg.html, Headers: headers, Files: msg.files})
	capture := storage.EmailCapture{Body: body, BlindCopies: blind, CaptureMetadata: msg.variables, Tags: msg.tags, Tracking: msg.tracking, DeliverySecurity: msg.deliverySecurity}
	var envelope []string
	for _, group := range [][]*mail.Address{msg.to, msg.cc, msg.bcc} {
		for _, address := range group {
			envelope = append(envelope, mailaddress.Spec(address.Address))
		}
	}
	capture.Source = captureSource(domain, envelope)
	if config.WorkspaceEnabled() {
		capture.CallbackRecipients = envelope
	}
	return capture
}

func buildMessageCaptures(ctx context.Context, msg *message, correlation, messageID, domain string) ([]storage.EmailCapture, error) {
	if msg.recipients == nil {
		return []storage.EmailCapture{buildMessageCapture(msg, correlation, messageID, domain)}, nil
	}
	captures := make([]storage.EmailCapture, 0, len(msg.to))
	primary := make(map[string]bool, len(msg.to))
	for _, address := range msg.to {
		primary[mailaddress.Key(address.Address)] = true
	}
	copiesSeen := make(map[string]bool)
	remaining, total := storage.MaxEmailBatchBytes, 0
	for _, address := range msg.to {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		variables := msg.recipients[mailaddress.Key(address.Address)]
		item, err := personalizeMessage(msg, address, variables.values, &remaining)
		if err != nil {
			return nil, err
		}
		capture := buildMessageCapture(item, correlation, messageID, domain)
		envelope := []string{mailaddress.Spec(address.Address)}
		for _, addresses := range [][]*mail.Address{item.cc, item.bcc} {
			for _, copy := range addresses {
				key := mailaddress.Key(copy.Address)
				if !primary[key] && !copiesSeen[key] {
					copiesSeen[key] = true
					envelope = append(envelope, mailaddress.Spec(copy.Address))
				}
			}
		}
		capture.Source = captureSource(domain, envelope)
		if config.WorkspaceEnabled() {
			capture.CallbackRecipients = envelope
		}
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			return nil, storage.ErrEmailBatchTooLarge
		}
		total += weight
		captures = append(captures, capture)
	}
	return captures, nil
}
