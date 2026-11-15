package linkcheck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScopedAddressInspectionIncludesResponsiveAndCSSSources(t *testing.T) {
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	html := fmt.Sprintf(`<picture><source srcset="data:image/png;base64,AAA 1x, %s/a,b 2x, https://مثال.إختبار/صورة 3x"></picture>
<img srcset="%s/one 1x, %s/two 2x"><link imagesrcset="%s/preload 1x">
<table background="%s/table"><tr><td style="background: URL('%s/inline'); mask: url(data:image/png;base64,AAA)"></td></tr></table>
<style>/* url(https://ignored.example.test/comment) */
.card {background-image: url(%s/stylesheet); list-style-image: url("https://example.test/a\29 b")}
.ignored:before {content: "url(https://ignored.example.test/string)"}
</style>`, receiver.URL, receiver.URL, receiver.URL, receiver.URL, receiver.URL, receiver.URL, receiver.URL)
	got := ExtractWebAddresses(&storage.Message{HTML: html})
	for _, want := range []string{receiver.URL + "/a,b", "https://مثال.إختبار/صورة", receiver.URL + "/one", receiver.URL + "/two", receiver.URL + "/preload", receiver.URL + "/table", receiver.URL + "/inline", receiver.URL + "/stylesheet", "https://example.test/a)b"} {
		if !slices.Contains(got.Links, want) {
			t.Errorf("missing detected address %q", want)
		}
	}
	for _, unwanted := range []string{"https://ignored.example.test/comment", "https://ignored.example.test/string"} {
		if slices.Contains(got.Links, unwanted) {
			t.Errorf("non-address CSS token %q was returned", unwanted)
		}
	}
	if got.Truncated {
		t.Error("ordinary CSS or srcset was marked incomplete")
	}
	if requests.Load() != 0 {
		t.Fatal("address inspection contacted a receiver")
	}
	if legacy := extractHTMLLinks(&storage.Message{HTML: html}); len(legacy) != 0 {
		t.Fatal("the separate legacy link checker was expanded")
	}
}

func TestEmbeddedAddressInspectionKeepsExistingBounds(t *testing.T) {
	var html strings.Builder
	html.WriteString(`<img srcset="`)
	for i := 0; i <= maxExtractedAddresses; i++ {
		fmt.Fprintf(&html, "https://example.test/%d 1x, ", i)
	}
	html.WriteString(`">`)
	got := ExtractWebAddresses(&storage.Message{HTML: html.String()})
	if len(got.Links) != maxExtractedAddresses || !got.Truncated {
		t.Fatalf("responsive address limit returned %d, truncated=%t", len(got.Links), got.Truncated)
	}
}

func TestEmbeddedAddressInspectionHandlesMalformedCSS(t *testing.T) {
	for _, css := range []string{
		`background: url("https://example.test/unterminated`,
		`background: URL(https://example.test/has whitespace)`,
		`background: url(https://example.test/unfinished`,
		`background: URL(url(url(url(https://example.test/unfinished`,
	} {
		got := ExtractWebAddresses(&storage.Message{HTML: `<div style='` + css + `'></div>`})
		if !got.Truncated || len(got.Links) != 0 {
			t.Errorf("malformed CSS was not reported as incomplete: %#v", got)
		}
	}
	broken := `<style>.ok{background:url(https://example.test/visible)} .bad{background:` + strings.Repeat("URL(", 10000) + `</style>`
	got := ExtractWebAddresses(&storage.Message{HTML: broken})
	if !got.Truncated || !slices.Equal(got.Links, []string{"https://example.test/visible"}) {
		t.Fatalf("nested malformed CSS did not preserve earlier results: %#v", got)
	}
}

func TestEmbeddedAddressInspectionCSSCaseEscapesAndDeduplication(t *testing.T) {
	html := `<img srcset="https://example.test/same 1x, https://[2001:db8::1]/صورة 2x">
<style>
.one { background: url(https://example.test/same); }
.two { background: \75rl('https://example.test/\1F3ED'); }
.three { background: UrL(https://example.test/up); }
.four { background: url(javascript:alert); }
</style>`
	got := ExtractWebAddresses(&storage.Message{HTML: html})
	want := []string{"https://example.test/same", "https://[2001:db8::1]/صورة", "https://example.test/🏭", "https://example.test/up"}
	if got.Truncated || !slices.Equal(got.Links, want) {
		t.Fatalf("embedded addresses: %#v", got)
	}
}

func TestResponsiveImageAddressUsesAttributeForElement(t *testing.T) {
	html := `<link rel="preload" as="image" srcset="https://example.test/wrong-link 1x" imagesrcset="https://example.test/link 1x">
<img srcset="https://example.test/image 1x" imagesrcset="https://example.test/wrong-image 1x">
<picture><source srcset="https://example.test/source 1x" imagesrcset="https://example.test/wrong-source 1x"></picture>`
	got := ExtractWebAddresses(&storage.Message{HTML: html})
	want := []string{"https://example.test/link", "https://example.test/image", "https://example.test/source"}
	if got.Truncated || !slices.Equal(got.Links, want) {
		t.Fatalf("unexpected responsive sources: %#v", got)
	}
}

func TestMalformedQuotedCSSURLReportsIncomplete(t *testing.T) {
	for _, css := range []string{
		`background: URL("https://example.test/first" "second")`,
		`background: url('https://example.test/first' 'second')`,
	} {
		got := ExtractWebAddresses(&storage.Message{HTML: `<style>.x {` + css + `}</style>`})
		if !got.Truncated || len(got.Links) != 0 {
			t.Errorf("malformed quoted CSS returned %#v", got)
		}
	}
}

func TestCSSURLKeepsQuotedAndEscapedValues(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`"https://example.test/a\"b"`, `https://example.test/a"b`},
		{`'https://example.test/a"b'`, `https://example.test/a"b`},
		{`"https://example.test/a\29 b"`, `https://example.test/a)b`},
		{`https://example.test/a\20  `, "https://example.test/a "},
		{`https://example.test/a\\ `, `https://example.test/a\`},
	} {
		if got, ok := cssURLValue(tc.input); !ok || got != tc.want {
			t.Errorf("valid CSS URL returned %q, %t", got, ok)
		}
	}
}

func TestCSSURLKeepsEscapedTrailingSpace(t *testing.T) {
	html := `<style>.one{background:url(https://example.test/a\ )}.two{background:url(https://example.test/b\   )}</style>`
	got := ExtractWebAddresses(&storage.Message{HTML: html})
	want := []string{"https://example.test/a ", "https://example.test/b "}
	if got.Truncated || !slices.Equal(got.Links, want) {
		t.Fatalf("escaped trailing spaces: %#v", got)
	}
}
