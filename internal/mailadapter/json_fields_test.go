package mailadapter

import (
	"strings"
	"testing"
)

func TestFoldCaseMatchesSimpleFoldComparison(t *testing.T) {
	for _, pair := range [][2]string{
		{"userσ@example.test", "userς@example.test"},
		{"userK@example.test", "userK@example.test"},
		{"userſ@example.test", "userS@example.test"},
		{"userß@example.test", "userss@example.test"},
		{"userİ@example.test", "useri@example.test"},
		{"one@example.test", "other@example.test"},
	} {
		if got, want := FoldCase(pair[0]) == FoldCase(pair[1]), strings.EqualFold(pair[0], pair[1]); got != want {
			t.Fatalf("case-fold key differs from EqualFold for %q and %q", pair[0], pair[1])
		}
	}
}
