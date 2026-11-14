package mailgun

import (
	"errors"
	"mime"
	"net/mail"
	"net/textproto"
	"slices"

	"github.com/coreydaley/messagepit/internal/storage"
)

// FormTags retains literal names while collapsing exact duplicate fields.
func FormTags(values []string) ([]string, error) {
	if len(values) > 10 {
		return nil, errors.New("too many tag fields")
	}
	var tags []string
	for _, value := range values {
		if !slices.Contains(tags, value) {
			tags = append(tags, value)
		}
	}
	if !storage.ValidEmailCaptureTags(tags) {
		return nil, errors.New("invalid application tags")
	}
	return tags, nil
}

// MIMEHeaderTags decodes repeated application tag headers without changing MIME.
func MIMEHeaderTags(headers mail.Header) ([]string, bool) {
	values := textproto.MIMEHeader(headers).Values("X-Mailgun-Tag")
	if len(values) > 10 {
		return nil, true
	}
	decoded := make([]string, 0, len(values))
	for _, value := range values {
		if len(value) > 32<<10 {
			return nil, true
		}
		tag, err := (&mime.WordDecoder{}).DecodeHeader(value)
		if err != nil {
			return nil, true
		}
		decoded = append(decoded, tag)
	}
	tags, err := FormTags(decoded)
	return tags, err != nil
}

// MergeTags retains the earlier source when the combined values exceed limits.
func MergeTags(tags, extra []string) ([]string, bool) {
	if len(extra) == 0 {
		return tags, false
	}
	merged := append([]string(nil), tags...)
	for _, value := range extra {
		if !slices.Contains(merged, value) {
			merged = append(merged, value)
		}
	}
	if !storage.ValidEmailCaptureTags(merged) {
		return tags, true
	}
	return merged, false
}

// addMIMEHeaderTags preserves form tags when header tags are invalid or exceed
// the remaining batch budget, leaving the raw header available for inspection.
func addMIMEHeaderTags(capture *storage.EmailCapture, headers mail.Header, available int) {
	values, invalid := MIMEHeaderTags(headers)
	if invalid {
		capture.CaptureTagsUnavailable = true
		return
	}
	if len(values) == 0 {
		return
	}
	previous := capture.Tags
	var overflow bool
	capture.Tags, overflow = MergeTags(previous, values)
	if overflow || len(capture.Tags) > len(previous) && storage.EmailCaptureWeight(*capture) > available {
		capture.Tags = previous
		capture.CaptureTagsUnavailable = true
	}
}
