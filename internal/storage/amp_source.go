package storage

import (
	"unicode/utf8"

	"github.com/jhillyerd/enmime/v2"
)

// Limit the decoded source included in a message detail response.
const maxAMPSourceBytes = 256 << 10

// inspectAMPSource returns a single non-attachment AMP alternative. It does not
// validate AMP markup; callers must display the result as text, never as HTML.
func inspectAMPSource(env *enmime.Envelope) (*string, bool) {
	if env == nil || env.Root == nil {
		return nil, false
	}
	var source *enmime.Part
	for _, part := range env.Root.DepthMatchAll(func(p *enmime.Part) bool {
		return p.ContentType == "text/x-amp-html"
	}) {
		alternative, attached, damaged := false, false, false
		for p := part; p != nil; p = p.Parent {
			if p.ContentType == "multipart/alternative" {
				alternative = true
			}
			if p.FileName != "" || p.ContentID != "" || p.ContentType == "message/rfc822" || (p.Disposition != "" && p.Disposition != "inline") {
				attached = true
			}
			for _, problem := range p.Errors {
				// The parser may legitimately synthesize plain text from a valid HTML fallback.
				if problem.Name != enmime.ErrorMissingRecipient && (problem.Name != enmime.ErrorPlainTextFromHTML || problem.Severe) {
					damaged = true
				}
			}
		}
		if !alternative || attached {
			continue
		}
		if source != nil || damaged || len(part.Content) > maxAMPSourceBytes || !utf8.Valid(part.Content) {
			return nil, true
		}
		source = part
	}
	if source == nil {
		return nil, false
	}
	text := string(source.Content)
	return &text, false
}
