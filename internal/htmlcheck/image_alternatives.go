package htmlcheck

import (
	"context"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

const (
	maxImageAlternativeHTMLBytes = 1 << 20
	maxImageAlternativeImages    = 200
)

// ImageAlternatives describes alt attributes on a bounded set of HTML images.
// Image positions are one-based in the parsed HTML document.
type ImageAlternatives struct {
	Images     int   `json:"images"`
	MissingAlt []int `json:"missing_alt"`
	EmptyAlt   []int `json:"empty_alt"`
	Truncated  bool  `json:"truncated"`
}

// InspectImageAlternatives inspects HTML without loading any resources. It does
// not judge whether alternative text is appropriate or an image is decorative.
func InspectImageAlternatives(ctx context.Context, source string) (ImageAlternatives, error) {
	result := ImageAlternatives{MissingAlt: []int{}, EmptyAlt: []int{}}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if len(source) > maxImageAlternativeHTMLBytes {
		result.Truncated = true
		return result, nil
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(source))
	if err != nil {
		return result, err
	}
	images := doc.Find("img")
	result.Truncated = images.Length() > maxImageAlternativeImages
	images.EachWithBreak(func(index int, image *goquery.Selection) bool {
		if index >= maxImageAlternativeImages || ctx.Err() != nil {
			return false
		}
		result.Images++
		value, exists := image.Attr("alt")
		switch {
		case !exists:
			result.MissingAlt = append(result.MissingAlt, index+1)
		case value == "":
			result.EmptyAlt = append(result.EmptyAlt, index+1)
		}
		return true
	})
	return result, ctx.Err()
}
