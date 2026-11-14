package smtpd

import (
	"context"
	"mime"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpApplicationMetadata extracts bounded sender-supplied metadata without
// rejecting or altering the original SMTP message when it cannot be represented.
func smtpApplicationMetadata(headers mail.Header) (map[string]string, bool) {
	fields, unavailable := smtpBaseApplicationMetadata(headers)
	if unavailable {
		return nil, true
	}
	args, unavailable := smtpEventArguments(headers)
	if unavailable {
		return nil, true
	}
	if len(args) == 0 {
		return fields, false
	}
	if fields == nil {
		fields = make(map[string]string, len(args))
	}
	for name, value := range args {
		if _, exists := fields[name]; exists {
			return nil, true
		}
		fields[name] = value
	}
	if !storage.ValidCaptureMetadata(fields) {
		return nil, true
	}
	return fields, false
}

// smtpBaseApplicationMetadata is the existing metadata weight reserved before
// adding optional SMTP event arguments to an expanded batch.
func smtpBaseApplicationMetadata(headers mail.Header) (map[string]string, bool) {
	fields, unavailable := smtpPMApplicationMetadata(headers)
	if unavailable {
		return nil, true
	}
	variables, err := mailadapter.VariableMetadata(context.Background(), headers["X-Mailgun-Variables"])
	if err != nil {
		return nil, true
	}
	if len(variables) == 0 {
		return fields, false
	}
	if fields == nil {
		fields = make(map[string]string, len(variables))
	}
	for name, value := range variables {
		if _, exists := fields[name]; exists {
			return nil, true
		}
		fields[name] = value
	}
	if !storage.ValidCaptureMetadata(fields) {
		return nil, true
	}
	return fields, false
}

func smtpEventArguments(headers mail.Header) (map[string]string, bool) {
	fields, err := smtpAPIFields(headers)
	if err != nil {
		return nil, true
	}
	raw, ok := fields["unique_args"]
	if !ok {
		return nil, false
	}
	args, err := smtpAPIStringArguments(raw)
	return args, err != nil
}

func smtpPMApplicationMetadata(headers mail.Header) (map[string]string, bool) {
	const prefix = "x-pm-metadata-"
	const maxFields = 10
	keys := make([]string, 0, maxFields)
	reserved := make(map[string]bool)
	count := 0
	for key, values := range headers {
		name := strings.ToLower(key)
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		name = strings.TrimPrefix(name, prefix)
		count += len(values)
		if name == "" || len(name) > 20 || count > maxFields {
			return nil, true
		}
		keys = append(keys, key)
		reserved[name] = true
	}
	if count == 0 {
		return nil, false
	}
	sort.Strings(keys)
	fields := make(map[string]string, count)
	decoder := mime.WordDecoder{}
	for _, key := range keys {
		name := strings.TrimPrefix(strings.ToLower(key), prefix)
		for index, raw := range headers[key] {
			value, err := decoder.DecodeHeader(raw)
			if err != nil || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 80 || strings.ContainsFunc(value, unicode.IsControl) {
				return nil, true
			}
			field := name
			if index > 0 {
				for suffix := 1; ; suffix++ {
					field = name + strconv.Itoa(suffix)
					if len(field) > 20 {
						return nil, true
					}
					if !reserved[field] {
						break
					}
				}
			}
			fields[field] = value
			reserved[field] = true
		}
	}
	if !storage.ValidCaptureMetadata(fields) {
		return nil, true
	}
	return fields, false
}
