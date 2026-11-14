package postmark

import (
	"errors"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

// MIMEHeaderTracking reads requested settings without modifying the message.
// The second result reports invalid or duplicate values.
func MIMEHeaderTracking(headers mail.Header) (*storage.EmailTracking, bool) {
	openValues := textproto.MIMEHeader(headers).Values("X-PM-TrackOpens")
	linkValues := textproto.MIMEHeader(headers).Values("X-PM-TrackLinks")
	if len(openValues) > 1 || len(linkValues) > 1 {
		return nil, true
	}
	var opens *bool
	if len(openValues) == 1 {
		var enabled bool
		switch strings.ToLower(strings.TrimSpace(openValues[0])) {
		case "true":
			enabled = true
		case "false":
		default:
			return nil, true
		}
		opens = &enabled
	}
	var links string
	if len(linkValues) == 1 {
		links = strings.TrimSpace(linkValues[0])
		if links == "" {
			return nil, true
		}
	}
	tracking, err := trackingSettings(opens, links)
	return tracking, err != nil
}

// trackingSettings preserves requested settings without adding trackers.
func trackingSettings(opens *bool, links string) (*storage.EmailTracking, error) {
	var mode string
	switch links {
	case "":
	case "None":
		mode = "none"
	case "HtmlAndText":
		mode = "html-and-text"
	case "HtmlOnly":
		mode = "html-only"
	case "TextOnly":
		mode = "text-only"
	default:
		return nil, errors.New("invalid tracking setting")
	}
	if opens == nil && mode == "" {
		return nil, nil
	}
	return &storage.EmailTracking{Opens: opens, Links: mode}, nil
}

// outboundTracking uses the existing local defaults when no override was sent.
func outboundTracking(tracking *storage.EmailTracking) (bool, string) {
	opens, links := false, "None"
	if tracking == nil {
		return opens, links
	}
	if tracking.Opens != nil {
		opens = *tracking.Opens
	}
	switch tracking.Links {
	case "html-and-text":
		links = "HtmlAndText"
	case "html-only":
		links = "HtmlOnly"
	case "text-only":
		links = "TextOnly"
	}
	return opens, links
}
