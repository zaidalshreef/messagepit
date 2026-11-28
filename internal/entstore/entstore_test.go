package entstore

import (
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/internal/accessctl"
	"github.com/coreydaley/messagepit/internal/auditlog"
)

func TestPersistRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ent.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	st := NewState()
	st.Access = accessctl.Settings{
		SiteProtection:         true,
		DomainWhitelistEnabled: true,
		WhitelistedDomains:     []string{"mim.gov.sa"},
		InviteOnly:             true,
	}
	if _, err := st.Groups.Create("g1", "Admins", "", "owner"); err != nil {
		t.Fatal(err)
	}
	_ = st.Groups.AddMember("g1", "a@mim.gov.sa")
	if _, err := st.Invites.Add("b@mim.gov.sa", "a@mim.gov.sa", "tok-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Orgs.CreateOrg("mim", "MIM"); err != nil {
		t.Fatal(err)
	}
	st.Audit.Append(auditlog.Event{Actor: "a@mim.gov.sa", Action: "settings.update"})
	if err := db.AppendAudit(st.Audit.Snapshot()[0]); err != nil {
		t.Fatal(err)
	}
	if err := db.PersistAll(st); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	st2 := NewState()
	if err := db2.Hydrate(st2); err != nil {
		t.Fatal(err)
	}
	if !st2.Access.DomainWhitelistEnabled || len(st2.Access.WhitelistedDomains) != 1 {
		t.Fatalf("%+v", st2.Access)
	}
	if len(st2.Groups.List()) != 1 || !st2.Invites.Has("b@mim.gov.sa") {
		t.Fatalf("groups=%v invites=%v", st2.Groups.List(), st2.Invites.Pending())
	}
	o, _, _ := st2.Orgs.Snapshot()
	if len(o) != 1 || o[0].ID != "mim" {
		t.Fatalf("%+v", o)
	}
	if st2.Audit.Len() != 1 {
		t.Fatalf("audit %d", st2.Audit.Len())
	}
}
