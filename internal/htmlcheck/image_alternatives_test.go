package htmlcheck

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestInspectImageAlternatives(t *testing.T) {
	cases := []struct {
		name, source   string
		images         int
		missing, empty []int
		truncated      bool
	}{
		{"empty document", "", 0, []int{}, []int{}, false},
		{"attributes and inert markup", `<img><IMG ALT=""><img alt="  "><img alt="Label"><!-- <img> --><script>"<img>"</script>`, 4, []int{1}, []int{2}, false},
		{"exact image limit", strings.Repeat(`<img alt="">`, maxImageAlternativeImages), maxImageAlternativeImages, []int{}, nil, false},
		{"over image limit", strings.Repeat(`<img>`, maxImageAlternativeImages+1), maxImageAlternativeImages, nil, []int{}, true},
		{"exact source limit", strings.Repeat("x", maxImageAlternativeHTMLBytes-len("<img>")) + "<img>", 1, []int{1}, []int{}, false},
		{"over source limit", strings.Repeat("x", maxImageAlternativeHTMLBytes) + "<img>", 0, []int{}, []int{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := InspectImageAlternatives(context.Background(), tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if got.Images != tc.images || got.Truncated != tc.truncated {
				t.Fatalf("images=%d truncated=%v", got.Images, got.Truncated)
			}
			if tc.missing != nil && !reflect.DeepEqual(got.MissingAlt, tc.missing) {
				t.Fatalf("missing=%v", got.MissingAlt)
			}
			if tc.empty != nil && !reflect.DeepEqual(got.EmptyAlt, tc.empty) {
				t.Fatalf("empty=%v", got.EmptyAlt)
			}
			if tc.name == "exact image limit" && len(got.EmptyAlt) != maxImageAlternativeImages {
				t.Fatal("empty alt count changed")
			}
			if tc.name == "over image limit" && len(got.MissingAlt) != maxImageAlternativeImages {
				t.Fatal("missing alt count changed")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := InspectImageAlternatives(ctx, "<img>"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled scan: %v", err)
	}
}
