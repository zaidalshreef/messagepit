package postmark

import (
	"errors"

	"github.com/coreydaley/messagepit/internal/storage"
)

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
