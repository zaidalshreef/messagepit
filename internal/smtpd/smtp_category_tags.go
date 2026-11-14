package smtpd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/mail"
	"net/textproto"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpApplicationTags retains earlier valid sources when a later source is
// invalid or would exceed the shared tag limits.
func smtpApplicationTags(headers mail.Header) ([]string, bool) {
	tags, unavailable := smtpApplicationTag(headers)
	categories, invalid := smtpCategoryTags(headers)
	if invalid {
		unavailable = true
	} else {
		var overflow bool
		tags, overflow = mailgun.MergeTags(tags, categories)
		unavailable = unavailable || overflow
	}
	mailgunTags, invalid := mailgun.MIMEHeaderTags(headers)
	if invalid {
		return tags, true
	}
	merged, overflow := mailgun.MergeTags(tags, mailgunTags)
	return merged, unavailable || overflow
}

// smtpCategoryTags accepts one bounded JSON header without altering the message.
func smtpCategoryTags(headers mail.Header) ([]string, bool) {
	values := textproto.MIMEHeader(headers).Values(mailevents.SMTPAPIHeader)
	if len(values) == 0 || len(values) == 1 && strings.TrimSpace(values[0]) == "" {
		return nil, false
	}
	if len(values) != 1 || len(values[0]) > maxSMTPAPIHeaderBytes || !utf8.ValidString(values[0]) || !qa.ValidJSONSurrogates([]byte(values[0])) {
		return nil, true
	}
	decoder := json.NewDecoder(strings.NewReader(values[0]))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, true
	}
	var category json.RawMessage
	seen := false
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, true
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, true
		}
		if strings.EqualFold(key, "category") {
			if seen {
				return nil, true
			}
			seen, category = true, value
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, true
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, true
	}
	if !seen {
		return nil, false
	}
	category = bytes.TrimSpace(category)
	if len(category) == 0 {
		return nil, true
	}
	var result []string
	switch category[0] {
	case '"':
		var name string
		if err := json.Unmarshal(category, &name); err != nil {
			return nil, true
		}
		result = []string{name}
	case '[':
		var names []*string
		if err := json.Unmarshal(category, &names); err != nil {
			return nil, true
		}
		for _, name := range names {
			if name == nil {
				return nil, true
			}
			result = append(result, *name)
		}
	default:
		return nil, true
	}
	if !storage.ValidEmailCaptureTags(result) {
		return nil, true
	}
	return result, false
}
