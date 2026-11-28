package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestEnvironmentEmailFacetsSummarizeTheScopedSearch(t *testing.T) {
	setup("email_facets")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Facets")
	otherID := newSearchTestEnvironment(t, ctx, "Other facets")
	base := int64(1_700_000_000_000)
	attachment := "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"edge\"\r\n\r\n" +
		"--edge\r\nContent-Type: text/plain\r\n\r\nreport\r\n" +
		"--edge\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=\"report.txt\"\r\n\r\ndata\r\n--edge--"
	alice1 := storeEmailAt(t, ctx, environmentID, "From: Alice <Alice@Example.test>\r\nTo: you@example.test, team@example.test\r\nSubject: facet one", "one", base)
	alice2 := storeEmailAt(t, ctx, environmentID, "From: Alice <alice@example.test>\r\nTo: you@example.test\r\nSubject: facet two\r\n"+attachment, "", base+1000)
	bob := storeEmailAt(t, ctx, environmentID, "From: Bob <bob@example.test>\r\nTo: team@example.test\r\nSubject: facet three", "three", base+2000)
	storeEmailAt(t, ctx, otherID, "From: Mallory <mallory@example.test>\r\nTo: you@example.test\r\nSubject: facet other", "other", base+3000)
	if err := MarkRead([]string{alice1}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(alice2, []string{"otp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(bob, []string{"otp", "billing"}); err != nil {
		t.Fatal(err)
	}

	facets, err := EnvironmentEmailFacets(ctx, environmentID, "", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if facets.Total != 3 || facets.Unread != 2 || facets.Attachments != 1 || facets.Tagged != 2 {
		t.Fatalf("unexpected counts: %+v", facets)
	}
	wantSenders := []AddressFacet{{Address: "alice@example.test", Name: "Alice", Count: 2}, {Address: "bob@example.test", Name: "Bob", Count: 1}}
	if !reflect.DeepEqual(facets.Senders, wantSenders) {
		t.Errorf("senders: got %+v", facets.Senders)
	}
	wantRecipients := []AddressFacet{{Address: "team@example.test", Count: 2}, {Address: "you@example.test", Count: 2}}
	if !reflect.DeepEqual(facets.Recipients, wantRecipients) {
		t.Errorf("recipients: got %+v", facets.Recipients)
	}
	wantTags := []TagFacet{{Name: "otp", Count: 2}, {Name: "billing", Count: 1}}
	if !reflect.DeepEqual(facets.Tags, wantTags) {
		t.Errorf("tags: got %+v", facets.Tags)
	}

	filtered, err := EnvironmentEmailFacets(ctx, environmentID, "from:alice", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 2 || len(filtered.Senders) != 1 || filtered.Senders[0].Address != "alice@example.test" {
		t.Errorf("query was not applied: %+v", filtered)
	}
	empty, err := EnvironmentEmailFacets(ctx, environmentID, "subject:nothing-matches", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Total != 0 || empty.Senders == nil || empty.Recipients == nil || empty.Tags == nil || len(empty.Senders) != 0 {
		t.Errorf("empty results should use empty lists: %+v", empty)
	}
	if _, err := EnvironmentEmailFacets(ctx, "", "", "UTC"); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Errorf("unscoped facets were allowed: %v", err)
	}
}
