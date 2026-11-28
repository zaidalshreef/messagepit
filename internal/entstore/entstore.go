// Package entstore persists Studio enterprise P0 state (accessctl, groups,
// invites, audit, orgs) to SQLite — clean-room twin for v0.2.
//
// Public sources / plan:
//   - docs/sprints/mim-api-studio-enterprise-platform-plan.md
//   - https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/admin-dashboard
package entstore

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/coreydaley/messagepit/internal/accessctl"
	"github.com/coreydaley/messagepit/internal/auditlog"
	"github.com/coreydaley/messagepit/internal/studioorg"
	"github.com/coreydaley/messagepit/internal/usergroup"
	"github.com/coreydaley/messagepit/internal/userinvite"

	_ "modernc.org/sqlite"
)

// Sources cites plan + EE admin docs.
func Sources() []string {
	return []string{
		"https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/admin-dashboard",
		"docs/sprints/mim-api-studio-enterprise-platform-plan.md",
	}
}

// DB is a SQLite-backed enterprise store.
type DB struct {
	sql *sql.DB
}

// Open creates or opens a SQLite file and migrates schema.
func Open(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("path required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// Close releases the DB.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

func (d *DB) migrate() error {
	_, err := d.sql.Exec(`
CREATE TABLE IF NOT EXISTS kv (
  key TEXT PRIMARY KEY NOT NULL,
  value TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS audit_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL DEFAULT 'success'
);
`)
	return err
}

func (d *DB) putJSON(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(
		`INSERT INTO kv(key, value, updated_at) VALUES(?,?,?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, string(b), time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (d *DB) getJSON(key string, dest any) (bool, error) {
	var raw string
	err := d.sql.QueryRow(`SELECT value FROM kv WHERE key=?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), dest)
}

// SaveAccessSettings persists accessctl.Settings.
func (d *DB) SaveAccessSettings(s accessctl.Settings) error {
	cfg, err := accessctl.ValidateSettings(s)
	if err != nil {
		return err
	}
	return d.putJSON("access_settings", cfg)
}

// LoadAccessSettings returns saved settings or DefaultEnterprise when missing.
func (d *DB) LoadAccessSettings() (accessctl.Settings, error) {
	var s accessctl.Settings
	ok, err := d.getJSON("access_settings", &s)
	if err != nil {
		return accessctl.Settings{}, err
	}
	if !ok {
		return accessctl.DefaultEnterprise(), nil
	}
	return accessctl.ValidateSettings(s)
}

// SaveGroups replaces the groups snapshot.
func (d *DB) SaveGroups(groups []usergroup.Group) error {
	if groups == nil {
		groups = []usergroup.Group{}
	}
	return d.putJSON("groups", groups)
}

// LoadGroups returns saved groups (empty slice if none).
func (d *DB) LoadGroups() ([]usergroup.Group, error) {
	var groups []usergroup.Group
	ok, err := d.getJSON("groups", &groups)
	if err != nil {
		return nil, err
	}
	if !ok || groups == nil {
		return []usergroup.Group{}, nil
	}
	return groups, nil
}

// SaveInvites replaces pending invites.
func (d *DB) SaveInvites(invites []userinvite.Invite) error {
	if invites == nil {
		invites = []userinvite.Invite{}
	}
	return d.putJSON("invites", invites)
}

// LoadInvites returns pending invites.
func (d *DB) LoadInvites() ([]userinvite.Invite, error) {
	var invites []userinvite.Invite
	ok, err := d.getJSON("invites", &invites)
	if err != nil {
		return nil, err
	}
	if !ok || invites == nil {
		return []userinvite.Invite{}, nil
	}
	return invites, nil
}

// AppendAudit inserts one audit event.
func (d *DB) AppendAudit(e auditlog.Event) error {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	if e.Outcome == "" {
		e.Outcome = "success"
	}
	_, err := d.sql.Exec(
		`INSERT INTO audit_events(at, actor, action, target, detail, outcome) VALUES(?,?,?,?,?,?)`,
		e.At.UTC().Format(time.RFC3339Nano), e.Actor, e.Action, e.Target, e.Detail, e.Outcome,
	)
	return err
}

// LoadAudit returns events oldest-first.
func (d *DB) LoadAudit() ([]auditlog.Event, error) {
	rows, err := d.sql.Query(`SELECT at, actor, action, target, detail, outcome FROM audit_events ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auditlog.Event
	for rows.Next() {
		var e auditlog.Event
		var at string
		if err := rows.Scan(&at, &e.Actor, &e.Action, &e.Target, &e.Detail, &e.Outcome); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			t, err = time.Parse(time.RFC3339, at)
			if err != nil {
				return nil, err
			}
		}
		e.At = t
		out = append(out, e)
	}
	return out, rows.Err()
}

// orgSnapshot is persisted org/project/member state.
type orgSnapshot struct {
	Orgs     []studioorg.Org     `json:"orgs"`
	Projects []studioorg.Project `json:"projects"`
	Members  []studioorg.Member  `json:"members"`
}

// SaveOrgs persists org hierarchy + members.
func (d *DB) SaveOrgs(orgs []studioorg.Org, projects []studioorg.Project, members []studioorg.Member) error {
	return d.putJSON("orgs", orgSnapshot{Orgs: orgs, Projects: projects, Members: members})
}

// LoadOrgs returns org hierarchy (empty if none).
func (d *DB) LoadOrgs() (orgs []studioorg.Org, projects []studioorg.Project, members []studioorg.Member, err error) {
	var snap orgSnapshot
	ok, err := d.getJSON("orgs", &snap)
	if err != nil {
		return nil, nil, nil, err
	}
	if !ok {
		return []studioorg.Org{}, []studioorg.Project{}, []studioorg.Member{}, nil
	}
	return snap.Orgs, snap.Projects, snap.Members, nil
}
