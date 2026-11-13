package smtpd

import (
	"mime"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpApplicationMetadata extracts bounded sender-supplied metadata without
// rejecting or altering the original SMTP message when it cannot be represented.
func smtpApplicationMetadata(headers mail.Header) (map[string]string, bool) {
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
