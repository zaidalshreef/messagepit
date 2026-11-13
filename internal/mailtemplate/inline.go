package mailtemplate

import (
	"bytes"
	"io"
	"strings"

	"github.com/vanng822/go-premailer/premailer"
	"golang.org/x/net/html"
)

const (
	maxInlineDocumentBytes = 256 << 10
	maxInlineStylesBytes   = 16 << 10
	maxInlineElements      = 1000
	maxInlineRules         = 128
)

// InlineCSS applies bounded embedded style blocks without fetching remote CSS.
// Documents without style blocks retain their original bytes.
func InlineCSS(source string) (result string, err error) {
	// A malformed selector must not crash the capture listener or expose content.
	defer func() {
		if recover() != nil {
			result, err = "", ErrInvalid
		}
	}()
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	elements, styleBytes, rules := 0, 0, 0
	hasStyle, inStyle := false, false
	for {
		kind := tokenizer.Next()
		switch kind {
		case html.ErrorToken:
			if tokenizer.Err() != io.EOF {
				return "", ErrInvalid
			}
			if !hasStyle {
				return source, nil
			}
			if len(source) > maxInlineDocumentBytes || elements > maxInlineElements || styleBytes > maxInlineStylesBytes || rules > maxInlineRules {
				return "", ErrInvalid
			}
			options := premailer.NewOptions()
			options.KeepBangImportant = true
			inliner, createErr := premailer.NewPremailerFromString(source, options)
			if createErr != nil {
				return "", ErrInvalid
			}
			output, transformErr := inliner.Transform()
			if transformErr != nil || len(output) > MaxOutputBytes {
				return "", ErrInvalid
			}
			return output, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			elements++
			name, _ := tokenizer.TagName()
			if string(name) == "style" {
				hasStyle, inStyle = true, true
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "style" {
				inStyle = false
			}
		case html.TextToken:
			if inStyle {
				raw := tokenizer.Raw()
				styleBytes += len(raw)
				rules += bytes.Count(raw, []byte{'{'}) + bytes.Count(raw, []byte{','})
			}
		}
	}
}
