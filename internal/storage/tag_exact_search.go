package storage

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
)

type exactTagFilter struct {
	name    string
	exclude bool
}

func searchSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// extractExactTags removes JSON-quoted literal tag terms before the existing
// search parser removes quotes. Malformed terms must match nothing, including
// when this search is used for bulk read or delete operations.
func extractExactTags(search string) (string, []exactTagFilter, bool) {
	const prefix = "tag-exact:"
	const maxEncodedTag = 24002
	var rest strings.Builder
	filters := []exactTagFilter{}
	quoted := false
	for i := 0; i < len(search); {
		if !quoted && (i == 0 || searchSpace(search[i-1])) {
			start := i
			exclude := search[i] == '-' || search[i] == '!'
			if exclude {
				i++
			}
			if len(search)-i >= len(prefix) && strings.EqualFold(search[i:i+len(prefix)], prefix) {
				value := i + len(prefix)
				if value >= len(search) || search[value] != '"' {
					return "", nil, false
				}
				end := value + 1
				escaped := false
				for ; end < len(search) && end-value < maxEncodedTag; end++ {
					c := search[end]
					if escaped {
						escaped = false
					} else if c == '\\' {
						escaped = true
					} else if c == '"' {
						break
					}
				}
				if end >= len(search) || end-value >= maxEncodedTag || end+1 < len(search) && !searchSpace(search[end+1]) {
					return "", nil, false
				}
				raw := []byte(search[value : end+1])
				var name string
				if !utf8.Valid(raw) || !qa.ValidJSONSurrogates(raw) || json.Unmarshal(raw, &name) != nil || !ValidEmailTag(name) {
					return "", nil, false
				}
				filters = append(filters, exactTagFilter{name: name, exclude: exclude})
				rest.WriteByte(' ')
				i = end + 1
				continue
			}
			i = start
		}
		if search[i] == '"' {
			quoted = !quoted
		}
		rest.WriteByte(search[i])
		i++
	}
	return rest.String(), filters, true
}
