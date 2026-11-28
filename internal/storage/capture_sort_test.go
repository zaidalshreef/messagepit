package storage

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func newSearchTestEnvironment(t *testing.T, ctx context.Context, name string) string {
	t.Helper()
	group, err := CreateGroup(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("fixture environment unavailable")
	}
	return environments[0].ID
}

func storeEmailAt(t *testing.T, ctx context.Context, environmentID, headers, body string, created int64) string {
	t.Helper()
	message := []byte(headers + "\r\n\r\n" + body)
	id, err := StoreInEnvironment(ctx, environmentID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Created = ? WHERE ID = ?`, created, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func emailPageIDs(t *testing.T, ctx context.Context, environmentID, query, timezone, sort string, limit int) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for range 20 {
		page, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "email", query, timezone, sort, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Messages.([]MessageSummary) {
			ids = append(ids, item.ID)
		}
		if page.NextCursor == "" {
			return ids
		}
		cursor = page.NextCursor
	}
	t.Fatal("pagination did not finish")
	return nil
}

func TestEnvironmentEmailPagesSortByTimeAndSize(t *testing.T) {
	setup("capture_sort")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Sorting")
	otherID := newSearchTestEnvironment(t, ctx, "Other sorting")
	base := int64(1_700_000_000_000)
	// Two bodies share a length so equal sizes exercise the ID tie-break.
	bodies := []string{
		strings.Repeat("x", 300),
		strings.Repeat("x", 100),
		strings.Repeat("x", 500),
		strings.Repeat("x", 100),
		strings.Repeat("x", 200),
	}
	ids := make([]string, len(bodies))
	for index, body := range bodies {
		headers := "From: a@example.test\r\nTo: b@example.test\r\nSubject: sort-" + string(rune('a'+index))
		ids[index] = storeEmailAt(t, ctx, environmentID, headers, body, base+int64(index)*1000)
	}
	storeEmailAt(t, ctx, otherID, "From: a@example.test\r\nTo: b@example.test\r\nSubject: sort-z", strings.Repeat("x", 900), base+10_000)

	everything, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "email", "", "UTC", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]uint64{}
	for _, item := range everything.Messages.([]MessageSummary) {
		sizes[item.ID] = item.Size
	}
	if sizes[ids[1]] != sizes[ids[3]] || sizes[ids[2]] <= sizes[ids[0]] {
		t.Fatalf("fixture sizes do not cover ties and ordering: %v", sizes)
	}
	bySize := func(descending bool) []string {
		ordered := slices.Clone(ids)
		slices.SortFunc(ordered, func(a, b string) int {
			order := cmp.Or(cmp.Compare(sizes[a], sizes[b]), cmp.Compare(a, b))
			if descending {
				return -order
			}
			return order
		})
		return ordered
	}
	oldest := slices.Clone(ids)
	newest := slices.Clone(ids)
	slices.Reverse(newest)
	want := map[string][]string{
		"":         newest,
		"newest":   newest,
		"oldest":   oldest,
		"largest":  bySize(true),
		"smallest": bySize(false),
	}
	for _, query := range []string{"", "sort-"} {
		for sort, expected := range want {
			if got := emailPageIDs(t, ctx, environmentID, query, "UTC", sort, 2); !reflect.DeepEqual(got, expected) {
				t.Errorf("query %q sort %q: got %v, want %v", query, sort, got, expected)
			}
		}
	}

	for _, pair := range [][2]string{{"oldest", "newest"}, {"largest", "smallest"}, {"newest", "largest"}} {
		first, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "email", "", "UTC", pair[0], "", 2)
		if err != nil || first.NextCursor == "" {
			t.Fatalf("no continuation for %s: %v", pair[0], err)
		}
		if _, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "email", "", "UTC", pair[1], first.NextCursor, 2); !errors.Is(err, ErrInvalidCapturePage) {
			t.Errorf("a %s cursor was accepted for %s", pair[0], pair[1])
		}
	}
	if _, err := ListEnvironmentCapturePage(ctx, environmentID, "email", "", "UTC", "", 2); err != nil {
		t.Fatalf("default pages changed: %v", err)
	}
}

func TestEnvironmentCaptureSortRejectsUnsupportedValues(t *testing.T) {
	setup("capture_sort_invalid")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Invalid sorting")
	for _, test := range []struct{ kind, sort string }{
		{"email", "random"},
		{"email", "Oldest"},
		{"sms", "biggest"},
		{"webhook", "LARGEST"},
		{"tagged", "oldest"},
	} {
		if ValidCaptureSort(test.kind, test.sort) {
			t.Errorf("%s accepted sort %q", test.kind, test.sort)
		}
		if _, err := ListEnvironmentCapturePageSorted(ctx, environmentID, test.kind, "", "UTC", test.sort, "", 2); !errors.Is(err, ErrInvalidCapturePage) {
			t.Errorf("%s listed with sort %q", test.kind, test.sort)
		}
	}
	for _, kind := range []string{"email", "sms", "webhook"} {
		for _, sort := range []string{"", "newest", "oldest", "largest", "smallest"} {
			if !ValidCaptureSort(kind, sort) {
				t.Errorf("%s rejected sort %q", kind, sort)
			}
		}
	}
}
