package entstore

import (
	"github.com/coreydaley/messagepit/internal/accessctl"
	"github.com/coreydaley/messagepit/internal/auditlog"
	"github.com/coreydaley/messagepit/internal/studioorg"
	"github.com/coreydaley/messagepit/internal/usergroup"
	"github.com/coreydaley/messagepit/internal/userinvite"
)

// State is the in-memory enterprise surface backed by DB.
type State struct {
	Access  accessctl.Settings
	Groups  *usergroup.Registry
	Invites *userinvite.Registry
	Audit   *auditlog.Store
	Orgs    *studioorg.Registry
}

// NewState empty in-memory registries with default enterprise access settings.
func NewState() *State {
	return &State{
		Access:  accessctl.DefaultEnterprise(),
		Groups:  usergroup.New(),
		Invites: userinvite.New(),
		Audit:   auditlog.New(true),
		Orgs:    studioorg.New(),
	}
}

// Hydrate loads DB into state.
func (d *DB) Hydrate(st *State) error {
	if st == nil {
		return nil
	}
	s, err := d.LoadAccessSettings()
	if err != nil {
		return err
	}
	st.Access = s
	groups, err := d.LoadGroups()
	if err != nil {
		return err
	}
	st.Groups.LoadSnapshot(groups)
	invites, err := d.LoadInvites()
	if err != nil {
		return err
	}
	st.Invites.LoadSnapshot(invites)
	events, err := d.LoadAudit()
	if err != nil {
		return err
	}
	st.Audit.LoadSnapshot(events)
	orgs, projects, members, err := d.LoadOrgs()
	if err != nil {
		return err
	}
	st.Orgs.LoadSnapshot(orgs, projects, members)
	return nil
}

// PersistAll writes access/groups/invites/orgs (audit uses AppendAudit per event).
func (d *DB) PersistAll(st *State) error {
	if st == nil {
		return nil
	}
	if err := d.SaveAccessSettings(st.Access); err != nil {
		return err
	}
	if err := d.SaveGroups(st.Groups.List()); err != nil {
		return err
	}
	if err := d.SaveInvites(st.Invites.Pending()); err != nil {
		return err
	}
	o, p, m := st.Orgs.Snapshot()
	return d.SaveOrgs(o, p, m)
}
