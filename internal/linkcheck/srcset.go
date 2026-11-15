package linkcheck

import "strings"

// extractSrcsetAddresses follows the URL and descriptor boundaries of the
// HTML srcset algorithm. Descriptors are not used to choose an image.
func extractSrcsetAddresses(value string) []string {
	var addresses []string
	for pos := 0; pos < len(value); {
		for pos < len(value) && (htmlSpace(value[pos]) || value[pos] == ',') {
			pos++
		}
		start := pos
		for pos < len(value) && !htmlSpace(value[pos]) {
			pos++
		}
		candidate := value[start:pos]
		trimmed := strings.TrimRight(candidate, ",")
		if isWebAddress(trimmed) {
			addresses = append(addresses, trimmed)
		}
		if candidate != trimmed {
			continue
		}
		// A comma inside a descriptor's parentheses is not a separator.
		depth := 0
	descriptors:
		for pos < len(value) {
			char := value[pos]
			pos++
			switch char {
			case '(':
				depth++
			case ')':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 {
					break descriptors
				}
			}
		}
	}
	return addresses
}

func htmlSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\f'
}
