package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScopedAddressSearchDecodesStoredValues(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "decoded-addresses.db"))
	setup("decoded_address_search")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Decoded address filters")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Search")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("default environment unavailable")
	}
	env := environments[0].ID
	other, err := CreateProjectEnvironment(ctx, project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	store := func(environment, name string) string {
		t.Helper()
		encoded := mime.QEncoding.Encode("utf-8", name)
		body := []byte(fmt.Sprintf("From: %s <sender@example.test>\r\nTo: %s <to@example.test>\r\nCc: %s <cc@example.test>\r\nBcc: %s <bcc@example.test>\r\nReply-To: %s <reply@example.test>\r\nSubject: Synthetic\r\n\r\nBody", encoded, encoded, encoded, encoded, encoded))
		id, err := StoreInEnvironment(ctx, environment, &body, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(environment, query string, want ...string) {
		t.Helper()
		items, total, err := SearchEnvironmentMessages(environment, query, "", 0, 0, 10)
		var ids []string
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		slices.Sort(ids)
		slices.Sort(want)
		if err != nil || total != len(want) || !slices.Equal(ids, want) {
			t.Errorf("query %q: total=%d items=%d want=%d err=%v", query, total, len(ids), len(want), err)
		}
	}
	target := store(env, "Élodie & Co")
	control := store(env, "Other")
	foreign := store(other.ID, "Élodie & Co")
	for _, field := range []string{"from", "to", "cc", "bcc", "reply-to", "addressed"} {
		query := field + `:"Élodie & Co"`
		check(env, query, target)
		check(env, "-"+query, control)
		check(other.ID, query, foreign)
	}
	check(env, "from:Address")
	check(env, "-from:Address", target, control)
	check(env, "from:", target, control)
	check(env, "-from:", target, control)

	// Legacy JSON may store the same character using a Unicode escape.
	if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = replace(Metadata, ?, ?) WHERE ID = ?`, "Élodie", `\u00c9lodie`, target); err != nil {
		t.Fatal(err)
	}
	check(env, `from:"Élodie & Co"`, target)

	setNames := func(id, name string) {
		t.Helper()
		value, err := GetMetadata(id)
		if err != nil || value.From == nil || len(value.To) != 1 || len(value.Cc) != 1 || len(value.Bcc) != 1 || len(value.ReplyTo) != 1 {
			t.Fatal("synthetic address metadata unavailable")
		}
		value.From.Name, value.To[0].Name, value.Cc[0].Name, value.Bcc[0].Name, value.ReplyTo[0].Name = name, name, name, name, name
		if name == `École \/_100%` {
			value.To[0].Address = "user_100%/path@example.test"
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = ? WHERE ID = ?`, string(encoded), id); err != nil {
			t.Fatal(err)
		}
	}
	literal := store(env, "Literal")
	decoy := store(env, "Decoy")
	setNames(literal, `École \/_100%`)
	setNames(decoy, `École \/X100okay`)
	var metadata string
	if err := db.QueryRow(`SELECT Metadata FROM `+tenant("mailbox")+` WHERE ID = ?`, literal).Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	// JSON permits an escaped slash, including beside an escaped backslash.
	if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = ? WHERE ID = ?`, strings.ReplaceAll(metadata, "/", `\/`), literal); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"from", "to", "cc", "bcc", "reply-to", "addressed"} {
		query := field + `:"École \/_100%"`
		check(env, query, literal)
		check(env, "-"+query, target, control, decoy)
	}
	check(env, `from:"École \/"`, literal, decoy)
	check(env, `from:"École \/X100%"`)
	check(env, `to:user_100%/path`, literal)
	check(env, `-to:user_100%/path`, target, control, decoy)

	legacy := store(env, "Legacy")
	if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = '{}' WHERE ID = ?`, legacy); err != nil {
		t.Fatal(err)
	}
	check(env, `-from:"Élodie & Co"`, control, literal, decoy, legacy)
}

func TestScopedAddressSearchRejectsMalformedLegacyData(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "invalid-addresses.db"))
	setup("invalid_address_search")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Address validation")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Search")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("default environment unavailable")
	}
	env := environments[0].ID
	other, err := CreateProjectEnvironment(ctx, project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	message := []byte("From: target@example.test\r\nTo: target@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	good, err := StoreInEnvironment(ctx, env, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := StoreInEnvironment(ctx, other.ID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	set := func(id, metadata string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = ? WHERE ID = ?`, metadata, id); err != nil {
			t.Fatal(err)
		}
	}
	setSQLNull := func(id string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE `+tenant("mailbox")+` SET Metadata = NULL WHERE ID = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ metadata, query string }{
		{`{"From":`, "from:target"},
		{`{"From":"private-invalid-marker"}`, "from:private-invalid-marker"},
		{`{"From":{"Name":17}}`, "from:17"},
		{`{"From":{"Name":"first"},"FROM":{"Name":"private-invalid-marker"}}`, "from:private-invalid-marker"},
		{`{"To":"private-invalid-marker"}`, "to:private-invalid-marker"},
		{`{"To":["private-invalid-marker"]}`, "to:private-invalid-marker"},
		{`{"To":[{"Name":17}]}`, "to:17"},
		{`{"To":[{"Name":"first"}],"to":[{"Name":"private-invalid-marker"}]}`, "to:private-invalid-marker"},
	} {
		set(good, tc.metadata)
		for _, query := range []string{tc.query, "-" + tc.query} {
			items, total, err := SearchEnvironmentMessages(env, query, "", 0, 0, 10)
			if err == nil || len(items) != 0 || total != 0 || strings.Contains(err.Error(), "private-invalid-marker") {
				t.Errorf("malformed metadata query %q returned items=%d total=%d err=%v", query, len(items), total, err)
			}
		}
	}
	for i, metadata := range []string{`42`, `"private-invalid-marker"`, `[]`} {
		set(good, metadata)
		for _, query := range []string{"from:target", "-from:target", "to:target", "-to:target", "addressed:target", "-addressed:target"} {
			items, total, err := SearchEnvironmentMessages(env, query, "", 0, 0, 10)
			if err == nil || len(items) != 0 || total != 0 || strings.Contains(err.Error(), "private-invalid-marker") {
				t.Errorf("invalid root %d, query %q: items=%d total=%d err=%v", i, query, len(items), total, err)
			}
		}
	}
	setSQLNull(good)
	for _, query := range []string{"from:target", "-from:target", "to:target", "-to:target", "addressed:target", "-addressed:target"} {
		items, total, err := SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err == nil || len(items) != 0 || total != 0 {
			t.Errorf("SQL NULL metadata, query %q: items=%d total=%d err=%v", query, len(items), total, err)
		}
	}
	set(good, `{From:{Name:"target"}}`)
	for _, query := range []string{"from:missing", "-from:target"} {
		items, total, err := SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err == nil || len(items) != 0 || total != 0 {
			t.Errorf("JSON5 metadata, query %q: items=%d total=%d err=%v", query, len(items), total, err)
		}
	}
	set(good, `null`)
	items, total, err := SearchEnvironmentMessages(env, "from:target", "", 0, 0, 10)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatal("legacy null metadata should not match an address")
	}
	items, total, err = SearchEnvironmentMessages(env, "-from:target", "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("legacy null metadata should remain visible to a negative address search")
	}
	set(good, `{"From":null,"To":[null,{"Name":"Élodie & Co","Address":"to@example.test"}]}`)
	items, total, err = SearchEnvironmentMessages(env, `to:"Élodie & Co"`, "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("null legacy entries did not preserve a valid recipient")
	}
	set(foreign, `{"To":"private-invalid-marker"}`)
	items, total, err = SearchEnvironmentMessages(env, "to:to@example.test", "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("another environment's malformed metadata affected this search")
	}
	set(foreign, `{"From":`)
	items, total, err = SearchEnvironmentMessages(env, "to:to@example.test", "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("another environment's invalid JSON affected this search")
	}
	for _, metadata := range []string{`42`, `"private-invalid-marker"`, `[]`} {
		set(foreign, metadata)
		for _, query := range []string{"to:to@example.test", "-to:missing@example.test"} {
			items, total, err = SearchEnvironmentMessages(env, query, "", 0, 0, 10)
			if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
				t.Errorf("another environment's invalid root affected query %q", query)
			}
		}
	}
	setSQLNull(foreign)
	for _, query := range []string{"to:to@example.test", "-to:missing@example.test"} {
		items, total, err = SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
			t.Errorf("another environment's SQL NULL affected query %q", query)
		}
	}
	set(foreign, `{To:[{Address:"to@example.test"}]}`)
	for _, query := range []string{"to:to@example.test", "-to:missing@example.test"} {
		items, total, err = SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
			t.Errorf("another environment's JSON5 affected query %q", query)
		}
	}
	set(foreign, `{}`)
	set(good, `{"From":{"Name":"first"},"FROM":{"Name":"second"},"To":[{"Name":"matched","Address":"to@example.test"}]}`)
	for _, query := range []string{"addressed:matched", "-addressed:matched"} {
		items, total, err = SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err == nil || len(items) != 0 || total != 0 {
			t.Fatal("addressed search hid an ambiguous field behind another match")
		}
	}
	set(good, `{"frOM":{"naME":"É Mixed & Co","adDRESS":"sender@example.test"},"tO":[{"naME":"É Mixed & Co","adDRESS":"to@example.test"}]}`)
	for _, query := range []string{`from:"É Mixed & Co"`, `to:"É Mixed & Co"`, `addressed:"É Mixed & Co"`} {
		items, total, err = SearchEnvironmentMessages(env, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
			t.Fatalf("mixed-case legacy keys did not match for %s", query)
		}
	}
	set(good, `{"From":{"Name":"É Old","NAME":"É New","Address":"sender@example.test"}}`)
	items, total, err = SearchEnvironmentMessages(env, `from:"É New"`, "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("duplicate field did not use the final decoded value")
	}
	items, total, err = SearchEnvironmentMessages(env, `from:"É Old"`, "", 0, 0, 10)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatal("duplicate field exposed an overridden value")
	}
	set(good, `{"From":{"Name":"É Old","NAME":null,"Address":"sender@example.test"}}`)
	items, total, err = SearchEnvironmentMessages(env, `from:"É Old"`, "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != good {
		t.Fatal("null duplicate did not preserve the decoded value")
	}
}

func TestStandaloneAddressSearchKeepsLegacyBehavior(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "standalone-addresses.db"))
	setup("standalone_address_search")
	defer Close()
	for _, address := range []string{"mark_100@example.test", "markX100@example.test"} {
		message := []byte(fmt.Sprintf("From: %s <%s>\r\nTo: target@example.test\r\nSubject: Synthetic\r\n\r\nBody", mime.QEncoding.Encode("utf-8", "Élodie"), address))
		if _, err := Store(&message, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"from:mark_100", "from:mark%100"} {
		items, total, err := Search(query, "", 0, 0, 10)
		if err != nil || total != 2 || len(items) != 2 {
			t.Fatalf("standalone wildcard %q: total=%d err=%v", query, total, err)
		}
	}
	for _, query := range []string{"-from:mark_100", "from:Élodie"} {
		items, total, err := Search(query, "", 0, 0, 10)
		if err != nil || total != 0 || len(items) != 0 {
			t.Fatalf("standalone query %q: total=%d err=%v", query, total, err)
		}
	}
}
