package mimeparser

import (
	"testing"

	"github.com/jhillyerd/enmime/v2/mediatype"
)

func TestExtendedNamesHandleMalformedSegmentsAndQuotedParameters(t *testing.T) {
	cases := []struct{ name, header, want string }{
		{"language and quoted semicolon", `attachment; note="a;b"; filename*=iso-8859-1'en'caf%E9.txt`, "café.txt"},
		{"unknown charset with ASCII", `attachment; filename*=x-unknown''name%20one.txt`, "name one.txt"},
		{"invalid escape uses fallback", `attachment; filename="fallback.txt"; filename*=iso-8859-1''bad%ZZ.txt`, "fallback.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, params, _, err := ParseMediaType(tc.header)
			if err != nil || kind != "attachment" || params["filename"] != tc.want {
				t.Fatalf("parsed disposition %q filename %q, error %v; want %q", kind, params["filename"], err, tc.want)
			}
		})
	}
}

func TestMalformedContinuationsDoNotReplaceTheExistingParserResult(t *testing.T) {
	for _, header := range []string{
		`attachment; filename="fallback.txt"; filename*0*=iso-8859-1''caf%E9; filename*2*=.txt`,
		`attachment; filename="fallback.txt"; filename*0*=iso-8859-1''caf%E9; filename*0*=.txt`,
	} {
		_, original, _, err := mediatype.Parse(header)
		if err != nil {
			t.Fatal(err)
		}
		_, got, _, err := ParseMediaType(header)
		if err != nil || got["filename"] != original["filename"] {
			t.Fatalf("malformed header changed filename from %q to %q: %v", original["filename"], got["filename"], err)
		}
	}
}
