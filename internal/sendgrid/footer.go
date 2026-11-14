package sendgrid

import (
	"encoding/json"
	"errors"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/net/html"
)

const maxFooterBytes = 64 << 10

type mailFooter struct {
	enabled    bool
	text, html string
}

// parseMailFooter validates the supported setting without changing the
// existing behavior for other mail settings.
func parseMailFooter(raw json.RawMessage) (mailFooter, error) {
	var footer mailFooter
	if len(raw) == 0 {
		return footer, nil
	}
	var settings struct {
		Footer json.RawMessage `json:"footer"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return footer, errors.New("invalid mail_settings")
	}
	if len(settings.Footer) == 0 {
		return footer, nil
	}
	invalid := errors.New("invalid mail_settings.footer")
	if !utf8.Valid(settings.Footer) || !qa.ValidJSONSurrogates(settings.Footer) || !uniqueRequestObject(settings.Footer) {
		return footer, invalid
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(settings.Footer, &fields) != nil {
		return footer, invalid
	}
	for name, value := range fields {
		switch strings.ToLower(name) {
		case "enable":
			var flag *bool
			if json.Unmarshal(value, &flag) != nil || flag == nil {
				return footer, invalid
			}
			footer.enabled = *flag
		case "text", "html":
			var text *string
			if json.Unmarshal(value, &text) != nil || text == nil || len(*text) > maxFooterBytes {
				return footer, invalid
			}
			if strings.EqualFold(name, "text") {
				footer.text = *text
			} else {
				footer.html = *text
			}
		default:
			return footer, invalid
		}
	}
	return footer, nil
}

// applyMailFooter checks the complete expanded text before allocating copies or
// writing captures, including when several recipients share one body.
func applyMailFooter(msg *mailSendRequest, prepared []preparedPersonalization, footer mailFooter) error {
	if !footer.enabled || (footer.text == "" && footer.html == "") {
		return nil
	}
	remaining := storage.MaxEmailBatchBytes
	for i, item := range prepared {
		weight := len(item.subject)
		for _, reply := range item.replies {
			weight += len(reply.Email) + len(reply.Name)
		}
		for _, part := range item.content {
			weight += len(part.Type) + len(part.Value)
			partType, params, err := mime.ParseMediaType(part.Type)
			if err != nil {
				return errors.New("invalid content type for footer")
			}
			applicable := (partType == "text/plain" && footer.text != "") || (partType == "text/html" && footer.html != "")
			charset := params["charset"]
			if applicable && charset != "" && !strings.EqualFold(charset, "utf-8") && !strings.EqualFold(charset, "utf8") {
				return errors.New("mail_settings.footer requires UTF-8 content")
			}
			switch partType {
			case "text/plain":
				if footer.text != "" {
					weight += 1 + len(footer.text)
				}
			case "text/html":
				weight += len(footer.html)
			}
		}
		recipients := len(msg.Personalizations[i].To)
		if weight > remaining/recipients {
			return errExpandedPersonalization
		}
		remaining -= weight * recipients
	}
	for i := range prepared {
		parts := append([]content(nil), prepared[i].content...)
		for j := range parts {
			switch mediaType(parts[j].Type) {
			case "text/plain":
				if footer.text != "" {
					parts[j].Value += "\n" + footer.text
				}
			case "text/html":
				if footer.html != "" {
					parts[j].Value = insertHTMLFooter(parts[j].Value, footer.html)
				}
			}
		}
		prepared[i].content = parts
	}
	return nil
}

func mediaType(value string) string {
	typeName, _, _ := strings.Cut(value, ";")
	return strings.ToLower(strings.TrimSpace(typeName))
}

// insertHTMLFooter preserves original markup and ignores tag-like text inside
// comments and scripts. Fragments without a body end tag are appended to.
func insertHTMLFooter(source, footer string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	offset := 0
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := tokenizer.Raw()
		if kind == html.EndTagToken {
			name, _ := tokenizer.TagName()
			if string(name) == "body" {
				return source[:offset] + footer + source[offset:]
			}
		}
		offset += len(raw)
	}
	return source + footer
}
