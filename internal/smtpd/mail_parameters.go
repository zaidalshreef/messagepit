package smtpd

import (
	"errors"
	"strconv"
	"strings"
)

var errInvalidSizeDeclaration = errors.New("501 5.5.4 Syntax error in parameters or arguments (invalid SIZE parameter)")
var errInvalidSMTPUTF8Declaration = errors.New("501 5.5.4 Syntax error in parameters or arguments (invalid SMTPUTF8 parameter)")

// Validate supported MAIL parameters while preserving existing handling of
// unrelated parameters. Avoid integer conversion of a valid 20-digit SIZE.
func validateMailParameters(parameters string, maximum int) error {
	var size string
	seenSize, seenSMTPUTF8 := false, false
	for _, parameter := range strings.FieldsFunc(parameters, func(r rune) bool { return r == ' ' || r == ',' }) {
		name, value, hasValue := strings.Cut(parameter, "=")
		if strings.EqualFold(name, "SMTPUTF8") {
			if seenSMTPUTF8 || hasValue {
				return errInvalidSMTPUTF8Declaration
			}
			seenSMTPUTF8 = true
			continue
		}
		if !strings.EqualFold(name, "SIZE") {
			continue
		}
		if seenSize || !hasValue || len(value) == 0 || len(value) > 20 {
			return errInvalidSizeDeclaration
		}
		seenSize = true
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
