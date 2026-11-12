package linkcheck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestExtractWebAddressesDoesNotContactDestinations(t *testing.T) {
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	message := &storage.Message{
		HTML: fmt.Sprintf(`<a href="%s/path?token=synthetic">Link</a><a href="%s/path?token=synthetic">Duplicate</a><a href="javascript:https://example.test/unsafe">Unsafe</a><a href="mailto:qa@example.test">Email</a><link rel="stylesheet" href="https://example.test/style.css"><img src="https://example.test/image.png">`, receiver.URL, receiver.URL),
		Text: "https://start.example.test/one and <https://[2001:db8::1]/verify>",
	}
	got := ExtractWebAddresses(message)
	want := []string{receiver.URL + "/path?token=synthetic", "https://example.test/style.css", "https://example.test/image.png", "https://start.example.test/one", "https://[2001:db8::1]/verify"}
	if !reflect.DeepEqual(got.Links, want) || got.Truncated {
		t.Fatalf("unexpected extracted addresses: %#v", got)
	}
	if requests.Load() != 0 {
		t.Fatal("extracting addresses contacted a destination")
	}
}

func TestExtractWebAddressesReportsLimits(t *testing.T) {
	var html strings.Builder
	for i := 0; i <= maxExtractedAddresses; i++ {
		fmt.Fprintf(&html, `<a href="https://example.test/%d">Link</a>`, i)
	}
	got := ExtractWebAddresses(&storage.Message{HTML: html.String()})
	if len(got.Links) != maxExtractedAddresses || !got.Truncated {
		t.Fatalf("address count limit was not reported: %d, %t", len(got.Links), got.Truncated)
	}
	got = ExtractWebAddresses(&storage.Message{HTML: strings.Repeat("x", maxAddressInputBytes+1), Text: "https://visible.example.test/path"})
	if !got.Truncated || !reflect.DeepEqual(got.Links, []string{"https://visible.example.test/path"}) {
		t.Fatalf("oversize source was not reported: %#v", got)
	}
	got = ExtractWebAddresses(&storage.Message{})
	if got.Links == nil || len(got.Links) != 0 || got.Truncated {
		t.Fatalf("empty message response is not explicit: %#v", got)
	}
}

func TestExtractWebAddressesPreservesUnicodeText(t *testing.T) {
	message := &storage.Message{
		HTML: `<a href="https://example.test/بريد/🏭?q=قيمة">Email</a><a href="https://مثال.إختبار/رابط">Arabic host</a>`,
		Text: "https://example.test/مرحبا/🏭?q=قيمة and <https://مثال.إختبار/تأكيد>",
	}
	want := []string{"https://example.test/بريد/🏭?q=قيمة", "https://مثال.إختبار/رابط", "https://example.test/مرحبا/🏭?q=قيمة", "https://مثال.إختبار/تأكيد"}
	if got := ExtractWebAddresses(message); !reflect.DeepEqual(got.Links, want) || got.Truncated {
		t.Fatalf("Unicode addresses were changed: %#v", got)
	}
}

func TestScopedExtractionDoesNotExpandLegacyDetection(t *testing.T) {
	message := &storage.Message{HTML: `<a href="https://مثال.إختبار/رابط">Arabic host</a>`, Text: "https://example.test/مرحبا"}
	if got := extractHTMLLinks(message); len(got) != 0 {
		t.Fatalf("legacy HTML link detection changed: %#v", got)
	}
	if got := extractTextLinks(message); len(got) != 0 {
		t.Fatalf("legacy text link detection changed: %#v", got)
	}
}
