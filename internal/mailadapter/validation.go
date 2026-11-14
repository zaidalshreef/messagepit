package mailadapter

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/internal/mimeparser"
)

const (
	ValidationOnlyHeader = "X-DevLab-Validate-Only"
	ValidatedHeader      = "X-MIM-DevLab-Validation-Only"
)

// ValidationOnly recognizes an explicit local validation request.
func ValidationOnly(r *http.Request) (bool, error) {
	values := r.Header.Values(ValidationOnlyHeader)
	if len(values) == 0 {
		return false, nil
	}
	if len(values) != 1 {
		return false, errors.New("invalid validation-only header")
	}
	switch {
	case strings.EqualFold(values[0], "true"):
		return true, nil
	case strings.EqualFold(values[0], "false"):
		return false, nil
	default:
		return false, errors.New("invalid validation-only header")
	}
}

// ValidateMIME applies the same bounded MIME parser used when storing email.
func ValidateMIME(body []byte) error {
	_, err := mimeparser.New().ReadEnvelope(bytes.NewReader(body))
	return err
}
