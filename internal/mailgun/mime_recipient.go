package mailgun

import (
	"bytes"
	"context"
	"errors"
	"mime"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/lithammer/shortuuid/v4"
)

var errPersonalizedMIME = mailadapter.ErrPersonalizedMIME

// PrepareSMTPRecipientMIME applies the same recipient-variable format used by
// MIME uploads to one SMTP envelope. It prepares captures without storing or
// sending them; the caller owns authorization, scheduling and atomic writes.
func PrepareSMTPRecipientMIME(ctx context.Context, environmentID string, raw []byte, recipients []string, containerData []byte) ([]storage.EmailCapture, error) {
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, errPersonalizedMIME
	}
	headers := textproto.MIMEHeader(message.Header).Values("X-Mailgun-Recipient-Variables")
	if len(headers) > 1 || len(headers) == 0 && containerData == nil {
		return nil, errPersonalizedMIME
	}
	captures, _, err := buildPersonalizedMIMECaptures(ctx, environmentID, raw, message, recipients, nil, "", nil, false, headers, containerData)
	if err != nil {
		if errors.Is(err, errTemplateStorage) || errors.Is(err, storage.ErrEmailBatchTooLarge) || mimeparser.IsPartLimitError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, errPersonalizedMIME
	}
	return captures, nil
}

func buildPersonalizedMIMECaptures(ctx context.Context, environmentID string, raw []byte, original *mail.Message, toFields []string, tags []string, correlation string, apiData []byte, apiPresent bool, headerData []string, containerData []byte) ([]storage.EmailCapture, string, error) {
	if len(headerData) > 1 {
		return nil, "", errPersonalizedMIME
	}
	var sources [][]byte
	if apiPresent {
		sources = append(sources, apiData)
	}
	if len(headerData) == 1 {
		sources = append(sources, []byte(headerData[0]))
	}
	if containerData != nil {
		sources = append(sources, containerData)
	}
	variables := make(map[string]recipientVariables)
	for _, source := range sources {
		parsed, err := parseRecipientVariables(ctx, source)
		if err != nil {
			return nil, "", err
		}
		for key, higher := range parsed {
			if current, ok := variables[key]; ok {
				for name, value := range higher.values {
					current.values[name] = value
				}
				variables[key] = current
			} else {
				variables[key] = higher
			}
		}
	}
	if len(variables) > maxRecipients {
		return nil, "", errPersonalizedMIME
	}
	for _, name := range []string{"Resent-To", "Resent-Cc", "Resent-Bcc"} {
		if len(original.Header[name]) != 0 {
			return nil, "", errPersonalizedMIME
		}
	}
	fields := map[string][]string{"to": append([]string(nil), toFields...)}
	if err := expandRecipientAddressField(fields, variables); err != nil {
		return nil, "", err
	}
	baseAddressBytes := 0
	for _, group := range [][]string{fields["to"], original.Header["To"]} {
		for _, value := range group {
			baseAddressBytes += len(value)
			if baseAddressBytes > maxAddressBytes {
				return nil, "", errPersonalizedMIME
			}
		}
	}
	inputAddressBytes := baseAddressBytes
	for _, group := range [][]string{original.Header["Cc"], original.Header["Bcc"]} {
		for _, value := range group {
			inputAddressBytes += len(value)
			if inputAddressBytes > maxAddressBytes {
				return nil, "", errPersonalizedMIME
			}
		}
	}
	addresses, err := parseMIMEBatchRecipients(fields["to"])
	if err != nil {
		return nil, "", err
	}
	to := make(map[string]bool, len(addresses))
	for _, address := range addresses {
		to[strings.ToLower(address.Address)] = true
	}
	for key := range variables {
		if !to[key] {
			return nil, "", errPersonalizedMIME
		}
	}
	if _, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw)); err != nil {
		return nil, "", err
	}
	base, messageID, err := prepareMIMEHeaders(raw, original, correlation)
	if err != nil {
		return nil, "", err
	}
	captures := make([]storage.EmailCapture, 0, len(addresses))
	remaining, total := storage.MaxEmailBatchBytes, 0
	var template templateSnapshot
	for _, recipient := range addresses {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		values := variables[strings.ToLower(recipient.Address)].values
		addressBytes := baseAddressBytes
		blind, err := personalizedMIMEBlind(original.Header["Bcc"], recipient, values, to, &remaining, &addressBytes)
		if err != nil {
			return nil, "", err
		}
		rendered, err := mailadapter.PersonalizeMIMEBody(ctx, base, storage.MaxEmailBatchBytes-total, func(source string) (string, error) {
			if !strings.Contains(source, "%recipient") {
				return source, nil
			}
			return expandRecipientText(source, recipient, values, &remaining)
		})
		if err != nil {
			return nil, "", err
		}
		rendered, err = personalizedMIMEHeaders(ctx, rendered, recipient, values, &remaining)
		if err != nil {
			return nil, "", err
		}
		// Keep recipient values out of template source so they cannot become
		// executable template syntax. Substitute opaque markers after rendering.
		markers := make(map[string]string)
		prefix := ""
		prepare := func(source string) (string, error) {
			if !strings.Contains(source, "%recipient") {
				return source, nil
			}
			return expandRecipientTextWith(source, recipient, values, &remaining, func(value string) string {
				if prefix == "" {
					prefix = "__devlab_" + shortuuid.New() + "_"
				}
				marker := prefix + strconv.Itoa(len(markers)) + "__"
				markers[marker] = value
				return marker
			})
		}
		finish := func(source string) (string, error) {
			if prefix == "" || !strings.Contains(source, prefix) {
				return source, nil
			}
			result, err := mailadapter.ReplaceLiteral(mailadapter.LiteralReplacer(markers), source, min(remaining, mailtemplate.MaxOutputBytes))
			if err == nil {
				remaining -= len(result)
			}
			return result, err
		}
		rendered, _, err = renderMIMETemplate(ctx, environmentID, rendered, storage.MaxEmailBatchBytes-total, &template, prepare, finish)
		if err != nil {
			return nil, "", err
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(rendered))
		if err != nil {
			return nil, "", errPersonalizedMIME
		}
		visibleCopies := make(map[string]bool)
		copyCount := 0
		for _, value := range parsed.Header["Cc"] {
			if len(value) > maxAddressBytes-addressBytes {
				return nil, "", errPersonalizedMIME
			}
			addressBytes += len(value)
			if strings.TrimSpace(value) == "" {
				continue
			}
			copies, err := mail.ParseAddressList(value)
			if err != nil {
				return nil, "", errPersonalizedMIME
			}
			copyCount += len(copies)
			if copyCount > maxRecipients {
				return nil, "", errPersonalizedMIME
			}
			for _, copy := range copies {
				key := strings.ToLower(copy.Address)
				if to[key] {
					return nil, "", errPersonalizedMIME
				}
				visibleCopies[key] = true
			}
		}
		filtered := blind[:0]
		for _, copy := range blind {
			if !visibleCopies[strings.ToLower(copy.Address)] {
				filtered = append(filtered, copy)
			}
		}
		blind = filtered
		if _, err := mimeparser.New().ReadEnvelope(bytes.NewReader(rendered)); err != nil {
			return nil, "", err
		}
		metadata, metadataErr := mailadapter.VariableMetadata(ctx, parsed.Header["X-Mailgun-Variables"])
		capture := storage.EmailCapture{Body: rendered, BlindCopies: blind, CaptureMetadata: metadata, CaptureMetadataUnavailable: metadataErr != nil, Tags: tags}
		if config.WorkspaceEnabled() {
			capture.CallbackRecipients = []string{recipient.Address}
		}
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			return nil, "", storage.ErrEmailBatchTooLarge
		}
		total += weight
		captures = append(captures, capture)
	}
	return captures, messageID, nil
}

func parseMIMEBatchRecipients(fields []string) ([]*mail.Address, error) {
	seen := make(map[string]bool)
	var result []*mail.Address
	total, count := 0, 0
	for _, field := range fields {
		total += len(field)
		if total > maxAddressBytes || !validHeader(field) {
			return nil, errPersonalizedMIME
		}
		if strings.TrimSpace(field) == "" {
			continue
		}
		parsed, err := mail.ParseAddressList(field)
		if err != nil {
			return nil, errPersonalizedMIME
		}
		for _, address := range parsed {
			count++
			if count > maxRecipients {
				return nil, errPersonalizedMIME
			}
			key := strings.ToLower(address.Address)
			if !seen[key] {
				seen[key] = true
				result = append(result, address)
			}
		}
	}
	if len(result) == 0 {
		return nil, errPersonalizedMIME
	}
	return result, nil
}

func personalizedMIMEBlind(fields []string, recipient *mail.Address, values map[string]string, to map[string]bool, remaining, addressBytes *int) ([]mail.Address, error) {
	seen := make(map[string]bool)
	var result []mail.Address
	count := 0
	for _, field := range fields {
		value, err := decodePersonalizedMIMEHeader(field, recipient, values, remaining)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		if len(value) > maxAddressBytes-*addressBytes {
			return nil, errPersonalizedMIME
		}
		*addressBytes += len(value)
		addresses, err := mail.ParseAddressList(value)
		if err != nil {
			return nil, errPersonalizedMIME
		}
		count += len(addresses)
		if count > maxRecipients {
			return nil, errPersonalizedMIME
		}
		for _, address := range addresses {
			key := strings.ToLower(address.Address)
			if to[key] {
				return nil, errPersonalizedMIME
			}
			if !seen[key] {
				seen[key] = true
				result = append(result, *address)
				if len(result) > maxRecipients {
					return nil, errPersonalizedMIME
				}
			}
		}
	}
	return result, nil
}

func decodeMIMEHeader(source string) (string, error) {
	decoded, err := mailadapter.DecodeMIMEHeader(source)
	if err != nil {
		return "", errPersonalizedMIME
	}
	return decoded, nil
}

func decodePersonalizedMIMEHeader(source string, recipient *mail.Address, values map[string]string, remaining *int) (string, error) {
	decoded, err := decodeMIMEHeader(source)
	if err != nil {
		return "", err
	}
	rendered, err := expandRecipientText(decoded, recipient, values, remaining)
	if err != nil {
		return "", err
	}
	if !validHeader(rendered) {
		return "", errPersonalizedMIME
	}
	return rendered, nil
}

func personalizedMIMEHeaders(ctx context.Context, raw []byte, recipient *mail.Address, values map[string]string, remaining *int) ([]byte, error) {
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, errPersonalizedMIME
	}
	indices := make(map[string]int)
	raw, err = tools.RewriteMessageHeaders(raw, func(name string, field []byte) ([]byte, error) {
		canonical := textproto.CanonicalMIMEHeaderKey(name)
		if strings.EqualFold(name, "To") || strings.EqualFold(name, "X-Mailgun-Recipient-Variables") {
			return nil, nil
		}
		index := indices[canonical]
		indices[canonical]++
		if index >= len(message.Header[canonical]) {
			return nil, errPersonalizedMIME
		}
		source := message.Header[canonical][index]
		if strings.EqualFold(name, "X-SMTPAPI") {
			return personalizeSMTPAPIHeader(ctx, name, source, field, recipient, values, remaining)
		}
		if strings.EqualFold(name, "X-Mailgun-Template-Variables") {
			return personalizeTemplateVariablesHeader(ctx, name, source, field, recipient, values, remaining)
		}
		if strings.EqualFold(name, "X-Mailgun-Variables") {
			decoded, err := decodeMIMEHeader(source)
			if err != nil {
				if strings.Contains(source, "%recipient") {
					return nil, err
				}
				return field, nil
			}
			return personalizeMIMEVariableHeader(ctx, name, source, decoded, field, recipient, values, remaining)
		}
		decoded, err := decodeMIMEHeader(source)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(decoded, "%recipient") {
			return field, nil
		}
		value, err := expandRecipientText(decoded, recipient, values, remaining)
		if err != nil || !validHeader(value) {
			if err != nil {
				return nil, err
			}
			return nil, errPersonalizedMIME
		}
		if value == decoded {
			return field, nil
		}
		switch strings.ToLower(name) {
		case "content-type", "content-transfer-encoding", "content-disposition", "content-id", "mime-version", "message-id", "date", "received", "return-path", "dkim-signature", "domainkey-signature", "x-messagepit-correlation-id":
			return nil, errPersonalizedMIME
		case "from", "sender", "reply-to", "cc":
			addresses, err := mail.ParseAddressList(value)
			if err != nil || len(addresses) == 0 {
				return nil, errPersonalizedMIME
			}
			formatted := make([]string, len(addresses))
			for i, address := range addresses {
				formatted[i] = address.String()
			}
			value = strings.Join(formatted, ", ")
		default:
			value = mime.QEncoding.Encode("utf-8", value)
		}
		if len(name)+2+len(value) > 998 {
			return nil, errPersonalizedMIME
		}
		ending := "\n"
		if bytes.HasSuffix(field, []byte("\r\n")) {
			ending = "\r\n"
		}
		return []byte(name + ": " + value + ending), nil
	})
	if err != nil {
		return nil, err
	}
	return tools.SetMessageHeader(raw, "To", recipient.String())
}
