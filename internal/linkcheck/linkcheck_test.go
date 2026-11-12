package linkcheck

import (
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

var (
	testHTML = `
	<html>
	<head>
		<link rel=stylesheet href="http://remote-host/style.css"></link>
		<script async src="https://www.googletagmanager.com/gtag/js?id=ignored"></script>
	</head>
	<body>
		<div>
			<p><a href="http://example.com">HTTP link</a></p>
			<p><a href="https://example.com">HTTPS link</a></p>
			<p><a href="HTTPS://EXAMPLE.COM">HTTPS link</a></p>
			<p><a href="http://localhost">Localhost link</a> (ignored)</p>
			<p><a href="https://localhost">Localhost link</a> (ignored)</p>
			<p><a href='https://127.0.0.1'>Single quotes link</a> (ignored)</p>
			<p><img src=https://example.com/image.jpg></p>
			<p href="http://invalid-link.com">This should be ignored</p>
			<p><a href="http://link with spaces">Link with spaces</a></p>
			<p><a href="http://example.com/?blaah=yes&amp;test=true">URL-encoded characters</a></p>
		</div>
	</body>
	</html>`

	expectedHTMLLinks = []string{
		"http://example.com",
		"https://example.com",
		"HTTPS://EXAMPLE.COM",
		"http://localhost",
		"https://localhost",
		"https://127.0.0.1",
		"http://link with spaces",
		"http://example.com/?blaah=yes&test=true",
		"http://remote-host/style.css",  // css
		"https://example.com/image.jpg", // images
	}

	testTextLinks = `This is a line with http://example.com https://example.com
		HTTPS://EXAMPLE.COM
		[http://localhost]
		www.google.com < ignored
		|||http://example.com/?some=query-string|||
		// RFC2396 appendix E states angle brackets are recommended for text/plain emails to
		// recognize potential spaces in between the URL
		<https://example.com/ link with spaces>
	`

	expectedTextLinks = []string{
		"http://example.com",
		"https://example.com",
		"HTTPS://EXAMPLE.COM",
		"http://localhost",
		"http://example.com/?some=query-string",
		"https://example.com/ link with spaces",
	}
)

func TestLinkDetection(t *testing.T) {

	t.Log("Testing HTML link detection")

	m := storage.Message{}

	m.Text = testTextLinks
	m.HTML = testHTML

	textLinks := extractTextLinks(&m)

	if !reflect.DeepEqual(textLinks, expectedTextLinks) {
		t.Fatalf("Failed to detect text links correctly")
	}

	htmlLinks := extractHTMLLinks(&m)

	if !reflect.DeepEqual(htmlLinks, expectedHTMLLinks) {
		t.Fatalf("Failed to detect HTML links correctly")
	}
}

func TestIPv6LiteralLinksAreDetected(t *testing.T) {
	message := storage.Message{
		HTML: `<html><head><link rel="stylesheet" href="https://[2001:db8::1]:8443/style.css"></head><body><a href="http://[64:ff9b::6440:101]/verify">Verify</a><img src="http://[::1]/image.png"></body></html>`,
		Text: `Visit <https://[2001:db8::1]:8443/verify?x=1> or [http://[::1]/]`,
	}
	wantHTML := []string{"http://[64:ff9b::6440:101]/verify", "https://[2001:db8::1]:8443/style.css", "http://[::1]/image.png"}
	if got := extractHTMLLinks(&message); !reflect.DeepEqual(got, wantHTML) {
		t.Fatalf("HTML links = %#v, want %#v", got, wantHTML)
	}
	wantText := []string{"https://[2001:db8::1]:8443/verify?x=1", "http://[::1]/"}
	if got := extractTextLinks(&message); !reflect.DeepEqual(got, wantText) {
		t.Fatalf("text links = %#v, want %#v", got, wantText)
	}
}
