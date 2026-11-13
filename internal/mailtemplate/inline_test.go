package mailtemplate

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestInlineEmbeddedCSSWithoutNetwork(t *testing.T) {
	var requests atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer receiver.Close()
	input := `<html><head><link rel="stylesheet" href="` + receiver.URL + `/private.css"><style>p { color: red; }</style></head><body><p>Hello</p></body></html>`
	output, err := InlineCSS(input)
	if err != nil {
		t.Fatal(err)
	}
	document, err := goquery.NewDocumentFromReader(strings.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	style, _ := document.Find("p").Attr("style")
	if !strings.Contains(strings.ReplaceAll(style, " ", ""), "color:red") || !strings.Contains(output, receiver.URL+"/private.css") {
		t.Fatalf("embedded style was not inlined or external link was lost: %q", output)
	}
	if requests.Load() != 0 {
		t.Fatal("inlining contacted an external stylesheet")
	}
}

func TestInlineCSSBoundsAndRecovery(t *testing.T) {
	for name, input := range map[string]string{
		"too many elements":  `<style>p{color:red}</style>` + strings.Repeat(`<p>x</p>`, 1100),
		"too much css":       `<style>` + strings.Repeat(`p{color:red}`, 130) + `</style><p>x</p>`,
		"self-closing style": `<style/>` + strings.Repeat(`p{color:red}`, 130) + `</style><p>x</p>`,
		"large document":     `<style>p{color:red}</style>` + strings.Repeat("x", 300<<10),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := InlineCSS(input); err == nil {
				t.Fatal("unbounded inlining accepted")
			}
		})
	}
	if _, err := InlineCSS(`<style>p{color:red}</style><p>Retry</p>`); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
}

func TestInlineSelfClosingStyleStartTag(t *testing.T) {
	// HTML treats the slash on a non-void style element as a start tag.
	output, err := InlineCSS(`<STYLE/>p{color:red}</STYLE><p>Text</p>`)
	if err != nil {
		t.Fatal(err)
	}
	document, err := goquery.NewDocumentFromReader(strings.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	style, _ := document.Find("p").Attr("style")
	if !strings.Contains(strings.ReplaceAll(style, " ", ""), "color:red") {
		t.Fatal("style start tag was not inlined")
	}
}
