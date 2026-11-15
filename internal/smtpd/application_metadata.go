package smtpd

import (
	"context"
	"maps"
	"mime"
	"net/mail"
	"net/textproto"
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
	variables, err := mailadapter.MIMEHeaderMetadata(context.Background(), headers)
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

// smtpHeadersBeforeMessageTags estimates the same metadata budget as before
// message tags were interpreted. Captured MIME keeps its original headers.
func smtpHeadersBeforeMessageTags(headers mail.Header) mail.Header {
	baseline := maps.Clone(headers)
	for name := range baseline {
		if strings.EqualFold(name, "X-SES-MESSAGE-TAGS") {
			delete(baseline, name)
		}
	}
	return baseline
}

// Keep one otherwise-valid bounded capture when only new tag metadata would
// make it exceed the existing batch limit.
func omitOversizedSMTPMessageTags(capture *storage.EmailCapture, headers mail.Header) {
	if len(textproto.MIMEHeader(headers).Values("X-SES-MESSAGE-TAGS")) == 0 || storage.EmailCaptureWeight(*capture) <= storage.MaxEmailBatchBytes {
		return
	}
	baseline := *capture
	baseline.CaptureMetadata, baseline.CaptureMetadataUnavailable = smtpApplicationMetadata(smtpHeadersBeforeMessageTags(headers))
	if storage.EmailCaptureWeight(baseline) <= storage.MaxEmailBatchBytes {
		capture.CaptureMetadata, capture.CaptureMetadataUnavailable = nil, true
	}
}

type smtpMetadataResult struct {
	fields      map[string]string
	unavailable bool
}

// applySMTPMetadata retains the already-reserved batch and adds derived
// metadata only while it fits; incomplete maps are never exposed as complete.
func applySMTPMetadata(captures []storage.TimedEmailCapture, results []smtpMetadataResult, total int) {
	for i, result := range results {
		if result.unavailable {
			capture := &captures[i].Capture
			before := storage.EmailCaptureWeight(*capture)
			capture.CaptureMetadata, capture.CaptureMetadataUnavailable = nil, true
			total += storage.EmailCaptureWeight(*capture) - before
		}
	}
	for i, result := range results {
		if result.unavailable {
			continue
		}
		capture := &captures[i].Capture
		before := storage.EmailCaptureWeight(*capture)
		candidate := *capture
		candidate.CaptureMetadata, candidate.CaptureMetadataUnavailable = result.fields, false
		after := storage.EmailCaptureWeight(candidate)
		if after-before > storage.MaxEmailBatchBytes-total {
			candidate.CaptureMetadata, candidate.CaptureMetadataUnavailable = nil, true
			after = storage.EmailCaptureWeight(candidate)
		}
		*capture = candidate
		total += after - before
	}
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
