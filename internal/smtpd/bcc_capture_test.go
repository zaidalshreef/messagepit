package smtpd

import (
	"bytes"
	"context"
	"net"
	"net/mail"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestCapturePreservesExistingAndEnvelopeOnlyBlindRecipients(t *testing.T) {
	oldDB, oldLocal, oldOpen := config.Database, config.LocalAuth, config.OpenWorkspace
	config.Database = filepath.Join(t.TempDir(), "bcc.db")
	config.LocalAuth, config.OpenWorkspace = false, false
	t.Cleanup(func() { config.Database, config.LocalAuth, config.OpenWorkspace = oldDB, oldLocal, oldOpen })
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Bcc test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Bcc test")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	cases := []struct {
		name, bcc        string
		recipients, want []string
		lf               bool
	}{
		{"existing blind recipient", "Bcc: First <first@example.test>\r\n", []string{"visible@example.test", "first@example.test", "second@example.test"}, []string{"first@example.test", "second@example.test"}, false},
		{"existing blind recipient with LF headers", "Bcc: First <first@example.test>\r\n", []string{"visible@example.test", "first@example.test", "second@example.test"}, []string{"first@example.test", "second@example.test"}, true},
		{"empty Bcc header", "Bcc:\r\n", []string{"visible@example.test", "second@example.test"}, []string{"second@example.test"}, false},
		{"missing Bcc header", "", []string{"visible@example.test", "second@example.test"}, []string{"second@example.test"}, false},
		{"no missing recipients", "Bcc: First <first@example.test>\r\n", []string{"visible@EXAMPLE.test", "first@EXAMPLE.test"}, []string{"first@example.test"}, false},
	}
	for _, environment := range []struct{ name, id string }{{"standalone", ""}, {"scoped", envs[0].ID}} {
		config.OpenWorkspace = environment.id != ""
		for _, tc := range cases {
			t.Run(environment.name+"/"+tc.name, func(t *testing.T) {
				message := []byte("From: sender@example.test\r\nTo: visible@example.test\r\n" + tc.bcc + "Subject: Synthetic Bcc test\r\n\r\nBody\r\n")
				if tc.lf {
					message = bytes.ReplaceAll(message, []byte("\r\n"), []byte("\n"))
				}
				id, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", tc.recipients, message, nil, environment.id, nil)
				if err != nil || id == "" {
					t.Fatalf("capture failed: id=%q err=%v", id, err)
				}
				raw, err := storage.GetMessageRaw(id)
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := mail.ReadMessage(bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				if len(parsed.Header["Bcc"]) != 1 {
					t.Fatalf("captured %d Bcc headers; want one", len(parsed.Header["Bcc"]))
				}
				bcc, err := parsed.Header.AddressList("Bcc")
				if err != nil {
					t.Fatalf("invalid captured Bcc header: %q: %v", parsed.Header.Get("Bcc"), err)
				}
				var got []string
				for _, address := range bcc {
					got = append(got, address.Address)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("captured Bcc addresses %v; want %v", got, tc.want)
				}
				inspected, err := storage.ReadMessage(id)
				if err != nil {
					t.Fatal(err)
				}
				got = nil
				for _, address := range inspected.Bcc {
					got = append(got, address.Address)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("inspected Bcc addresses %v; want %v", got, tc.want)
				}
			})
		}
	}
}
