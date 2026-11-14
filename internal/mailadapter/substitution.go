package mailadapter

import (
	"sort"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

// MaxSubstitutions is the shared per-recipient literal tag limit.
const MaxSubstitutions = 550

// LiteralReplacer uses longest-tag-first, nonrecursive replacements. Callers
// validate keys and values before constructing it.
func LiteralReplacer(values map[string]string) *strings.Replacer {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	pairs := make([]string, 0, len(keys)*2)
	for _, key := range keys {
		pairs = append(pairs, key, values[key])
	}
	return strings.NewReplacer(pairs...)
}

type limitedReplacement struct {
	strings.Builder
	limit int
}

func (output *limitedReplacement) WriteString(value string) (int, error) {
	if len(value) > output.limit-output.Len() {
		return 0, storage.ErrEmailBatchTooLarge
	}
	return output.Builder.WriteString(value)
}

func (output *limitedReplacement) Write(value []byte) (int, error) {
	if len(value) > output.limit-output.Len() {
		return 0, storage.ErrEmailBatchTooLarge
	}
	return output.Builder.Write(value)
}

// ReplaceLiteral bounds the result before allocating beyond the supplied limit.
func ReplaceLiteral(replacer *strings.Replacer, source string, limit int) (string, error) {
	if limit < 0 {
		return "", storage.ErrEmailBatchTooLarge
	}
	if replacer == nil {
		if len(source) > limit {
			return "", storage.ErrEmailBatchTooLarge
		}
		return source, nil
	}
	output := limitedReplacement{limit: limit}
	if _, err := replacer.WriteString(&output, source); err != nil {
		return "", err
	}
	return output.String(), nil
}
