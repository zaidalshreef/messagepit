package linkcheck

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/coreydaley/messagepit/internal/storage"
)

var (
	addressTextRe    = regexp.MustCompile(`(?im)\bhttps?:\/\/[\-\w\p{L}\p{N}\p{M}\p{So}@:%_\+'!.~#?,&\/\/=;]+`)
	addressBracketRe = regexp.MustCompile(`(?im)<(https?:\/\/[\-\w\p{L}\p{N}\p{M}\p{So}@:%_\+'!.~#?,&\/\/=;][^>]+)>`)
	addressIPv6Re    = regexp.MustCompile(`(?i)\bhttps?:\/\/\[[a-z0-9:.%_-]+\](?::[0-9]+)?[/?#]?[\-\w\p{L}\p{N}\p{M}\p{So}@:%_+'!.~#?,&\/=;]*`)
)

const (
	maxAddressInputBytes  = 1 << 20
	maxExtractedAddresses = 200
)

// WebAddresses contains detected HTTP(S) addresses without contacting them.
type WebAddresses struct {
	Links     []string `json:"links"`
	Truncated bool     `json:"truncated"`
}

// ExtractWebAddresses scans bounded HTML and text sources. An oversized source
// is skipped and reported as incomplete; no addresses are contacted.
func ExtractWebAddresses(message *storage.Message) WebAddresses {
	result := WebAddresses{Links: make([]string, 0)}
	bounded := *message
	if len(bounded.HTML) > maxAddressInputBytes {
		bounded.HTML = ""
		result.Truncated = true
	}
	if len(bounded.Text) > maxAddressInputBytes {
		bounded.Text = ""
		result.Truncated = true
	}
	candidates, incompleteHTML := extractScopedHTMLAddresses(bounded.HTML)
	result.Truncated = result.Truncated || incompleteHTML
	candidates = append(candidates, extractAddressText(bounded.Text)...)
	seen := make(map[string]struct{})
	for _, candidate := range candidates {
		if !isWebAddress(candidate) {
			continue
		}
		if _, exists := seen[candidate]; exists {
			continue
		}
		if len(result.Links) == maxExtractedAddresses {
			result.Truncated = true
			break
		}
		seen[candidate] = struct{}{}
		result.Links = append(result.Links, candidate)
	}
	return result
}

// Only the non-contacting inspector uses the additional HTML sources.
func extractScopedHTMLAddresses(source string) ([]string, bool) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(source))
	if err != nil {
		return nil, true
	}
	addresses := extractHTMLDocumentLinks(doc, isWebAddress)
	doc.Find("img[srcset], source[srcset], link[imagesrcset]").Each(func(_ int, element *goquery.Selection) {
		attribute := "srcset"
		if goquery.NodeName(element) == "link" {
			attribute = "imagesrcset"
		}
		value, _ := element.Attr(attribute)
		addresses = append(addresses, extractSrcsetAddresses(value)...)
	})
	doc.Find("body[background], table[background], tr[background], td[background], th[background]").Each(func(_ int, element *goquery.Selection) {
		if value, ok := element.Attr("background"); ok && isWebAddress(value) {
			addresses = append(addresses, value)
		}
	})
	incomplete := false
	doc.Find("style, [style]").Each(func(_ int, element *goquery.Selection) {
		if value, ok := element.Attr("style"); ok {
			found, invalid := extractCSSAddresses(value)
			addresses = append(addresses, found...)
			incomplete = incomplete || invalid
		}
		if goquery.NodeName(element) == "style" {
			found, invalid := extractCSSAddresses(element.Text())
			addresses = append(addresses, found...)
			incomplete = incomplete || invalid
		}
	})
	return addresses, incomplete
}

func isWebAddress(candidate string) bool {
	parsed, err := url.Parse(candidate)
	return err == nil && (strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https")) && parsed.Hostname() != "" && parsed.Opaque == ""
}

func extractAddressText(text string) []string {
	addresses := make([]string, 0)
	for _, match := range addressTextRe.FindAllStringIndex(text, -1) {
		if match[0] == 0 || text[match[0]-1] != '<' {
			addresses = append(addresses, text[match[0]:match[1]])
		}
	}
	for _, match := range addressBracketRe.FindAllStringSubmatch(text, -1) {
		addresses = append(addresses, strings.ReplaceAll(match[1], "\n", ""))
	}
	return append(addresses, addressIPv6Re.FindAllString(text, -1)...)
}
