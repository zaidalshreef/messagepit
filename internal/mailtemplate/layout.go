package mailtemplate

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

var layoutContent = regexp.MustCompile(`\{\{\{\s*@content\s*\}\}\}`)

const layoutPreviewContent = "[Template @content goes here]"

// ValidateLayout checks that each supplied layout body has one content placeholder.
func ValidateLayout(layout Definition) error {
	if layout.Subject != "" || layout.Text == "" && layout.HTML == "" || len(layout.Text) > maxBodyBytes || len(layout.HTML) > maxBodyBytes {
		return ErrInvalid
	}
	for _, source := range []string{layout.Text, layout.HTML} {
		if source != "" && len(layoutContent.FindAllStringIndex(source, 2)) != 1 {
			return ErrInvalid
		}
	}
	return Validate(Definition{Subject: "Layout preview", Text: layoutContent.ReplaceAllString(layout.Text, layoutPreviewContent), HTML: layoutContent.ReplaceAllString(layout.HTML, layoutPreviewContent)})
}

// PreviewLayout renders layout variables with a descriptive placeholder.
func PreviewLayout(layout Definition, raw json.RawMessage) (Definition, error) {
	if err := ValidateLayout(layout); err != nil {
		return Definition{}, err
	}
	rendered, err := Render(Definition{Subject: "Layout preview", Text: layoutContent.ReplaceAllString(layout.Text, layoutPreviewContent), HTML: layoutContent.ReplaceAllString(layout.HTML, layoutPreviewContent)}, raw)
	if err != nil {
		return Definition{}, err
	}
	rendered.Subject = ""
	return rendered, nil
}

// RenderWithLayout renders the message and layout in their own root context.
// Already-rendered content is inserted without escaping a second time.
func RenderWithLayout(message Definition, layout *Definition, raw json.RawMessage) (Definition, error) {
	body, err := Render(message, raw)
	if err != nil || layout == nil {
		return body, err
	}
	if err := ValidateLayout(*layout); err != nil {
		return Definition{}, err
	}
	// The random marker cannot be supplied as literal source or model data. It is
	// replaced only after rendering so the inner and outer scopes remain separate.
	var model any
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if json.Unmarshal(raw, &model) != nil {
		return Definition{}, ErrInvalid
	}
	canonical, err := json.Marshal(model)
	if err != nil {
		return Definition{}, ErrInvalid
	}
	marker := ""
	for attempt := 0; attempt < 3; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return Definition{}, err
		}
		candidate := "DEVLABCONTENT" + hex.EncodeToString(random[:]) + "END"
		if !strings.Contains(string(canonical), candidate) && !strings.Contains(layout.Text, candidate) && !strings.Contains(layout.HTML, candidate) && !strings.Contains(body.Text, candidate) && !strings.Contains(body.HTML, candidate) {
			marker = candidate
			break
		}
	}
	if marker == "" {
		return Definition{}, ErrInvalid
	}
	outer := Definition{Subject: "Layout preview"}
	if message.Text != "" && layout.Text != "" {
		outer.Text = layoutContent.ReplaceAllString(layout.Text, marker)
	}
	if message.HTML != "" && layout.HTML != "" {
		outer.HTML = layoutContent.ReplaceAllString(layout.HTML, marker)
	}
	if outer.Text == "" && outer.HTML == "" {
		return body, nil
	}
	rendered, err := Render(outer, raw)
	if err != nil {
		return Definition{}, err
	}
	text, html := body.Text, body.HTML
	if outer.Text != "" {
		text = rendered.Text
	}
	if outer.HTML != "" {
		html = rendered.HTML
	}
	// Bound replacement before allocating; repeated placeholders inside a loop
	// can amplify the already-rendered message body.
	total := len(body.Subject) + len(text) + len(html)
	for _, part := range []struct{ source, content string }{{text, body.Text}, {html, body.HTML}} {
		count := strings.Count(part.source, marker)
		if count > 0 {
			total -= count * len(marker)
			if len(part.content) > (MaxOutputBytes-total)/count {
				return Definition{}, ErrInvalid
			}
			total += count * len(part.content)
		}
	}
	if total > MaxOutputBytes {
		return Definition{}, ErrInvalid
	}
	return Definition{Subject: body.Subject, Text: strings.ReplaceAll(text, marker, body.Text), HTML: strings.ReplaceAll(html, marker, body.HTML)}, nil
}
