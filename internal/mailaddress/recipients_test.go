package mailaddress

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseRecipientFields(t *testing.T) {
	got, err := ParseRecipientFields([]string{`"Doe, Jane" <Jane@example.test>, jane@example.test, Jane@EXAMPLE.test`, `"User@tag"@Example.test`, `Second <second@example.test>`})
	want := []string{"Jane@example.test", "jane@example.test", `"User@tag"@Example.test`, "second@example.test"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	for _, fields := range [][]string{
		nil, {""}, {"   "}, {"a@example.test", ""}, {"a@example.test\r\nBcc: other@example.test"},
		{"a@example.test\t"}, {"a@example.test\x00"}, {"a@example.test\xff"}, {"not-an-address"},
		{"a@example.test", "bad"}, {"undisclosed-recipients:;"}, {strings.Repeat("a", maxRecipientBytes+1)},
		{strings.Repeat("a", maxRecipientSpec) + "@example.test"}, {strings.Repeat("x@example.test,", maxRecipientEntries) + "x@example.test"},
	} {
		got, err := ParseRecipientFields(fields)
		if !errors.Is(err, ErrInvalidRecipients) || got != nil {
			t.Fatal("invalid input returned a partial result")
		}
	}
	boundary := strings.TrimSuffix(strings.Repeat("x@example.test,", maxRecipientEntries), ",")
	if got, err := ParseRecipientFields([]string{boundary}); err != nil || !reflect.DeepEqual(got, []string{"x@example.test"}) {
		t.Fatalf("1,000 raw duplicate recipients did not parse: %v", err)
	}
}
