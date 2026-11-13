package qa

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHeaderAssertionComparesCapturedValues(t *testing.T) {
	document := []byte(`{"X-Trace":["alpha","beta"],"x-trace":["third"],"X-Empty":[""],"X-No-Values":[]}`)
	for _, tc := range []struct{ request, want string }{
		{`{"name":"x-trace"}`, "match"},
		{`{"name":"X-TRACE","value":"beta"}`, "match"},
		{`{"name":"X-Trace","value":"third"}`, "match"},
		{`{"name":"X-Trace","value":"BETA"}`, "mismatch"},
		{`{"name":"X-Trace","value":"alpha,beta"}`, "mismatch"},
		{`{"name":"X-Empty","value":""}`, "match"},
		{`{"name":"X-No-Values"}`, "missing"},
		{`{"name":"X-Absent","value":""}`, "missing"},
	} {
		assertion, err := ParseHeaderAssertionRequest(context.Background(), []byte(tc.request))
		if err != nil {
			t.Fatalf("valid request rejected: %v", err)
		}
		got, err := CheckHeader(context.Background(), document, assertion)
		if err != nil || got != tc.want {
			t.Fatalf("check returned %q, %v; want %q", got, err, tc.want)
		}
	}
	for _, empty := range [][]byte{nil, []byte(`null`), []byte(`{}`)} {
		got, err := CheckHeader(context.Background(), empty, HeaderAssertion{Name: "X-Trace"})
		if err != nil || got != "missing" {
			t.Fatal("empty captured headers were not treated as missing")
		}
	}
}

func TestHeaderAssertionRejectsInvalidAndAmbiguousInput(t *testing.T) {
	for _, request := range []string{
		`{}`, `{"name":""}`, `{"name":"bad name"}`, `{"name":"X-A","value":null}`,
		`{"name":"X-A","extra":true}`, `{"name":"X-A","name":"X-B"}`,
		`{"name":"X-A","value":"one\r\ntwo"}`, `{"name":"X-A","value":"` + strings.Repeat("x", 2049) + `"}`,
		`{"name":"` + strings.Repeat("a", 257) + `"}`, `{"name":"X-A"} {}`,
	} {
		if _, err := ParseHeaderAssertionRequest(context.Background(), []byte(request)); !errors.Is(err, ErrInvalidHeaderRequest) {
			t.Fatal("invalid request was accepted")
		}
	}
	for _, document := range [][]byte{
		[]byte(`{"X-A":["one"],"X-A":["two"]}`),
		[]byte(`{"X-A":["one"],"\u0058-A":["two"]}`),
		[]byte(`{"X-A":"one"}`), []byte(`{"bad name":["one"]}`),
		[]byte(`{"X-A":["one"],"X-B":[42]}`), []byte(`{"X-A":["one\r\ntwo"]}`),
		[]byte(`{"X-A":["one"]} {}`), {0xff},
	} {
		if _, err := CheckHeader(context.Background(), document, HeaderAssertion{Name: "X-A"}); !errors.Is(err, ErrInvalidHeaderDocument) {
			t.Fatal("invalid or ambiguous captured headers were accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckHeader(ctx, []byte(`{"X-A":["one"]}`), HeaderAssertion{Name: "X-A"}); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled check was not stopped")
	}
}

func TestHeaderAssertionRespectsSizeLimits(t *testing.T) {
	request := `{"name":"X-A"}`
	atLimit := request + strings.Repeat(" ", MaxHeaderAssertionRequestBytes-len(request))
	if _, err := ParseHeaderAssertionRequest(context.Background(), []byte(atLimit)); err != nil {
		t.Fatalf("valid request at byte limit failed: %v", err)
	}
	if _, err := ParseHeaderAssertionRequest(context.Background(), []byte(atLimit+" ")); !errors.Is(err, ErrInvalidHeaderRequest) {
		t.Fatal("request over byte limit was accepted")
	}
	document := []byte(`{}` + strings.Repeat(" ", MaxCapturedHeaderJSONBytes-2))
	if result, err := CheckHeader(context.Background(), document, HeaderAssertion{Name: "X-A"}); err != nil || result != "missing" {
		t.Fatalf("valid document at byte limit failed: %q %v", result, err)
	}
	if _, err := CheckHeader(context.Background(), append(document, ' '), HeaderAssertion{Name: "X-A"}); !errors.Is(err, ErrInvalidHeaderDocument) {
		t.Fatal("document over byte limit was accepted")
	}
}
