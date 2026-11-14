package smtpd

import (
	"errors"
	"strconv"
	"strings"
)

var errInvalidSizeDeclaration = errors.New("501 5.5.4 Syntax error in parameters or arguments (invalid SIZE parameter)")

// validateMailSize checks the optional RFC 1870 declaration without converting
// an otherwise valid 20-digit value into a machine-sized integer.
func validateMailSize(parameters string, maximum int) error {
	var size string
	seen := false
	for _, parameter := range strings.FieldsFunc(parameters, func(r rune) bool { return r == ' ' || r == ',' }) {
		name, value, hasValue := strings.Cut(parameter, "=")
		if !strings.EqualFold(name, "SIZE") {
			continue
		}
		if seen || !hasValue || len(value) == 0 || len(value) > 20 {
			return errInvalidSizeDeclaration
		}
		seen = true
		for i := 0; i < len(value); i++ {
			if value[i] < '0' || value[i] > '9' {
				return errInvalidSizeDeclaration
			}
		}
		size = strings.TrimLeft(value, "0")
	}
	if maximum > 0 && size != "" {
		limit := strconv.Itoa(maximum)
		if len(size) > len(limit) || len(size) == len(limit) && size > limit {
			return maxSizeExceeded(maximum)
		}
	}
	return nil
}
