package twilio

import "strings"

// smartEncodeSMS applies the pinned local substitution map to an explicit
// request. Unmapped characters, including Arabic and emoji, stay unchanged.
func smartEncodeSMS(body string) string {
	var output strings.Builder
	output.Grow(len(body))
	for _, character := range body {
		if replacement, ok := smartEncodingReplacements[character]; ok {
			output.WriteString(replacement)
		} else {
			output.WriteRune(character)
		}
	}
	return output.String()
}
