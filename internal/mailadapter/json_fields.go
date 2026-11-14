package mailadapter

import (
	"strings"
	"unicode"
)

// FoldJSONField follows the Unicode simple case folding used by encoding/json.
func FoldJSONField(name string) string {
	return strings.Map(func(r rune) rune {
		minimum := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < minimum {
				minimum = next
			}
		}
		return minimum
	}, name)
}
