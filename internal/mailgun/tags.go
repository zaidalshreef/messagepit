package mailgun

import (
	"errors"
	"slices"

	"github.com/coreydaley/messagepit/internal/storage"
)

// formTags retains literal names while collapsing exact duplicate fields.
func formTags(values []string) ([]string, error) {
	if len(values) > 10 {
		return nil, errors.New("too many tag fields")
	}
	var tags []string
	for _, value := range values {
		if !slices.Contains(tags, value) {
			tags = append(tags, value)
		}
	}
	if !storage.ValidEmailCaptureTags(tags) {
		return nil, errors.New("invalid application tags")
	}
	return tags, nil
}
