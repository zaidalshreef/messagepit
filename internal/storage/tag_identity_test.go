package storage

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestLegacyTagCaseResolution(t *testing.T) {
	setup("tag_identity_legacy")
	defer Close()
	for _, name := range []string{"Case", "case"} {
		if _, err := db.Exec(`INSERT INTO `+tenant("tags")+` (Name, EnvironmentID) VALUES (?, '')`, name); err != nil {
			t.Fatal(err)
		}
	}
	if tags := GetAllTags(); !reflect.DeepEqual(tags, []string{"Case", "case"}) {
		t.Fatal("literal tag identities were collapsed")
	}
	if err := DeleteTag("CASE"); !errors.Is(err, errAmbiguousLegacyTag) {
		t.Fatal("ambiguous deletion did not fail")
	}
	if err := RenameTag("CASE", "renamed"); !errors.Is(err, errAmbiguousLegacyTag) {
		t.Fatal("ambiguous rename did not fail")
	}
	if err := DeleteTag("Case"); err != nil {
		t.Fatal(err)
	}
	if tags := GetAllTags(); !reflect.DeepEqual(tags, []string{"case"}) {
		t.Fatal("exact deletion changed the wrong tag")
	}
	if err := RenameTag("CASE", "Renamed"); err != nil {
		t.Fatal(err)
	}
	if tags := GetAllTags(); !reflect.DeepEqual(tags, []string{"Renamed"}) {
		t.Fatal("unambiguous legacy lookup did not retain case-insensitive behavior")
	}
}

func TestLegacyEnvironmentTagsUseExactIdentity(t *testing.T) {
	oldOpen := config.OpenWorkspace
	defer func() { config.OpenWorkspace = oldOpen }()
	setup("tag_identity_default")
	defer Close()
	config.OpenWorkspace = true
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	id, err := Store(&body, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"Case", "case"} {
		if _, err := ChangeEnvironmentEmailTag(ctx, LegacyEnvironmentID, id, tag, true); err != nil {
			t.Fatal(err)
		}
	}
	tags, err := ChangeEnvironmentEmailTag(ctx, LegacyEnvironmentID, id, "Case", false)
	if err != nil || len(tags) != 1 || !slices.Contains(tags, "case") {
		t.Fatal("exact removal changed the wrong default tag")
	}
	upper, err := ListEnvironmentTaggedEmails(ctx, LegacyEnvironmentID, "Case", "", 10)
	if err != nil || upper.Total == nil || *upper.Total != 0 {
		t.Fatal("removed tag still matched")
	}
	lower, err := ListEnvironmentTaggedEmails(ctx, LegacyEnvironmentID, "case", "", 10)
	if err != nil || lower.Total == nil || *lower.Total != 1 {
		t.Fatal("remaining tag did not match")
	}
}
