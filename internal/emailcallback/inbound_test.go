package emailcallback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/websession"
)

func incomingEmailFixture(t *testing.T, handler http.Handler) callbackFixture {
	t.Helper()
	fixture := newCallbackFixture(t, handler)
	oldInbound := config.ScopedInboundEmailPolicyFile
	t.Cleanup(func() { config.ScopedInboundEmailPolicyFile = oldInbound })
	config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = fixture.policy, ""
	return fixture
}

func openIncomingActor() context.Context {
	return websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
}

func TestIncomingEmailUsesSeparatePolicyAndRetriesSamePayload(t *testing.T) {
	type delivery struct {
		body       []byte
		simulation string
	}
	events := make(chan delivery, 2)
	var attempts atomic.Int32
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		events <- delivery{body: body, simulation: r.Header.Get("X-MIM-DevLab-Simulation")}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	raw := []byte("From: Sender <sender@example.test>\r\nTo: team+42@example.test\r\nSubject: Synthetic\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=test\r\n\r\n" +
		"--test\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPrivate مرحبا\r\n" +
		"--test\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=sample.bin\r\nContent-Transfer-Encoding: base64\r\n\r\nAAH+/w==\r\n" +
		"--test\r\nContent-Type: text/plain; charset=iso-8859-1\r\nContent-Disposition: attachment; filename=cafe.txt\r\nContent-Transfer-Encoding: base64\r\n\r\nY2Fm6Q==\r\n--test--\r\n")
	record, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := openIncomingActor()
	config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = "", fixture.policy
	if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "team+42@example.test"); !errors.Is(err, ErrIncomingEmailUnavailable) {
		t.Fatalf("delivery-event policy authorized an incoming message: %v", err)
	}
	config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = fixture.policy, ""
	if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL+"/other", "team+42@example.test"); !errors.Is(err, ErrIncomingEmailDenied) {
		t.Fatalf("unapproved destination was accepted: %v", err)
	}
	id, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "team+42@example.test")
	if err != nil {
		t.Fatal(err)
	}
	Start()
	var received []delivery
	for range 2 {
		select {
		case event := <-events:
			received = append(received, event)
		case <-time.After(8 * time.Second):
			t.Fatal("incoming callback and retry did not arrive")
		}
	}
	if !bytes.Equal(received[0].body, received[1].body) || received[0].simulation != "true" || received[1].simulation != "true" {
		t.Fatal("retry changed the payload or simulation label")
	}
	var payload struct {
		MessageID, OriginalRecipient, MailboxHash, TextBody string
		Attachments                                         []struct{ Name, Content string }
	}
	if err := json.Unmarshal(received[0].body, &payload); err != nil || payload.MessageID != id || payload.OriginalRecipient != "team+42@example.test" || payload.MailboxHash != "42" || !strings.Contains(payload.TextBody, "Private مرحبا") || len(payload.Attachments) != 2 {
		t.Fatal("receiver did not obtain the captured message and attachment")
	}
	attachments := make(map[string]string)
	for _, part := range payload.Attachments {
		attachments[part.Name] = part.Content
	}
	if attachments["sample.bin"] != "AAH+/w==" || attachments["cafe.txt"] != "Y2Fm6Q==" {
		t.Fatal("receiver did not obtain the original attachment bytes")
	}
	fixture.waitState(t, record, "completed")
	activity, err := storage.ReadEmailCallbackActivity(actor, storage.LegacyEnvironmentID, record)
	if err != nil || activity.Total != 1 || activity.Completed != 1 || len(activity.Recent) != 2 {
		t.Fatalf("retry activity was not recorded: %+v %v", activity, err)
	}
	encoded, _ := json.Marshal(activity)
	if strings.Contains(string(encoded), "Private") || strings.Contains(string(encoded), "team+42") || strings.Contains(string(encoded), fixture.server.URL) {
		t.Fatal("activity exposed message contents or callback destination")
	}
}

func TestIncomingEmailStopsWhenPolicyIsWithdrawn(t *testing.T) {
	var attempts atomic.Int32
	var path string
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	path = fixture.policy
	record := fixture.capture(t)
	if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatal(err)
	}
	Start()
	fixture.waitState(t, record, "stopped")
	if attempts.Load() != 1 {
		t.Fatal("withdrawn incoming policy did not stop retry")
	}
}

func TestIncomingEmailStopsOnAmbiguousPolicyAndRecovers(t *testing.T) {
	events := make(chan struct{}, 1)
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		events <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	record := fixture.capture(t)
	actor := openIncomingActor()
	if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(fixture.policy)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := strings.Replace(string(valid), `{"targets":`, `{"TARGETS":[],"targets":`, 1)
	if err := os.WriteFile(fixture.policy, []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	Start()
	fixture.waitState(t, record, "stopped")
	select {
	case <-events:
		t.Fatal("ambiguous policy permitted a queued callback")
	default:
	}
	if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); !errors.Is(err, ErrIncomingEmailUnavailable) {
		t.Fatalf("ambiguous incoming policy returned %v", err)
	}
	if err := os.WriteFile(fixture.policy, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatalf("corrected incoming policy did not recover: %v", err)
	}
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("corrected incoming policy did not deliver")
	}
}

func TestIncomingEmailStopsWhenSourceChanges(t *testing.T) {
	var attempts atomic.Int32
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	record := fixture.capture(t)
	if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatal(err)
	}
	database := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
	defer database.Close()
	changed := []byte("From: changed@example.test\r\nTo: receiver@example.test\r\nSubject: Changed\r\n\r\nChanged body")
	tx, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE mailbox SET Size = ? WHERE ID = ?`, len(changed), record); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = 0 WHERE ID = ?`, changed, record); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	Start()
	fixture.waitState(t, record, "stopped")
	if attempts.Load() != 0 {
		t.Fatal("a changed capture was sent to the receiver")
	}
}

func TestIncomingEmailStopsAfterModeChangeAndTokenRevocation(t *testing.T) {
	for _, mode := range []string{"open_to_local", "local_to_open", "revoked_token"} {
		t.Run(mode, func(t *testing.T) {
			var attempts atomic.Int32
			fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				attempts.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			record := fixture.capture(t)
			actor := openIncomingActor()
			var token storage.ServiceToken
			if mode == "local_to_open" {
				config.OpenWorkspace, config.LocalAuth = false, true
				ctx := context.Background()
				if err := storage.CreateLocalUser(ctx, "incoming-writer", "synthetic-writer-password"); err != nil {
					t.Fatal(err)
				}
				principal, err := storage.AuthenticateLocalUser(ctx, "incoming-writer", "synthetic-writer-password")
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.AddGroupMember(ctx, storage.LegacyGroupID, principal.Issuer, principal.Subject); err != nil {
					t.Fatal(err)
				}
				if err := storage.GrantProjectRole(ctx, storage.LegacyProjectID, principal.Issuer, principal.Subject, access.Developer); err != nil {
					t.Fatal(err)
				}
				actor = websession.WithPrincipal(ctx, principal)
			} else if mode == "revoked_token" {
				config.OpenWorkspace, config.LocalAuth = false, true
				var err error
				token, _, err = storage.IssueServiceToken(context.Background(), storage.LegacyEnvironmentID, "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				actor = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
			}
			if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
				t.Fatal(err)
			}
			if mode == "open_to_local" {
				config.OpenWorkspace, config.LocalAuth = false, true
			} else if mode == "local_to_open" {
				config.OpenWorkspace, config.LocalAuth = true, false
			} else if err := storage.RevokeServiceToken(context.Background(), token.EnvironmentID, token.ID); err != nil {
				t.Fatal(err)
			}
			Start()
			fixture.waitState(t, record, "stopped")
			if attempts.Load() != 0 {
				t.Fatal("unauthorized queued email reached the receiver")
			}
		})
	}
}

func TestIncomingEmailBoundsInFlightPayloads(t *testing.T) {
	entered := make(chan struct{}, 3)
	release := make(chan struct{}, 3)
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(func() { close(release) })
	record := fixture.capture(t)
	for range 3 {
		if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
			t.Fatal(err)
		}
	}
	Start()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("two incoming callbacks did not reach the receiver")
		}
	}
	select {
	case <-entered:
		t.Fatal("more than two incoming payloads were in flight")
	case <-time.After(200 * time.Millisecond):
	}
	release <- struct{}{}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("waiting callback did not recover after capacity was released")
	}
	release <- struct{}{}
	release <- struct{}{}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		activity, err := storage.ReadEmailCallbackActivity(context.Background(), storage.LegacyEnvironmentID, record)
		if err == nil && activity.Completed == 3 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("incoming callbacks did not finish after capacity was released")
}

func TestIncomingEmailDoesNotFollowRedirects(t *testing.T) {
	var downstream atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downstream.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	record := fixture.capture(t)
	if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatal(err)
	}
	Start()
	fixture.waitState(t, record, "failed")
	if downstream.Load() != 0 {
		t.Fatal("incoming email followed a redirect")
	}
}

func TestIncomingEmailServiceCredentialAndDeletedCapture(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		t.Run(map[bool]string{false: "active", true: "deleted"}[deleted], func(t *testing.T) {
			events := make(chan struct{}, 1)
			fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				events <- struct{}{}
				w.WriteHeader(http.StatusOK)
			}))
			record := fixture.capture(t)
			config.OpenWorkspace, config.LocalAuth = false, true
			token, _, err := storage.IssueServiceToken(context.Background(), storage.LegacyEnvironmentID, "writer", access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
			if _, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
				t.Fatal(err)
			}
			if deleted {
				if err := storage.DeleteEnvironmentRecord(context.Background(), "email", record, storage.LegacyEnvironmentID); err != nil {
					t.Fatal(err)
				}
			}
			Start()
			if deleted {
				select {
				case <-events:
					t.Fatal("deleted capture was sent")
				case <-time.After(1200 * time.Millisecond):
				}
				return
			}
			select {
			case <-events:
			case <-time.After(5 * time.Second):
				t.Fatal("active service credential did not deliver the simulation")
			}
			fixture.waitState(t, record, "completed")
		})
	}
}

func TestIncomingEmailCanceledWhileCapacityIsFullRecovers(t *testing.T) {
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	record := fixture.capture(t)
	for range cap(incomingBuildSlots) {
		incomingBuildSlots <- struct{}{}
	}
	ctx, cancel := context.WithCancel(openIncomingActor())
	cancel()
	_, err := SimulateIncomingEmail(ctx, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test")
	for range cap(incomingBuildSlots) {
		<-incomingBuildSlots
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled capacity wait returned %v", err)
	}
	if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatalf("incoming simulation did not recover after capacity was released: %v", err)
	}
}

func TestIncomingEmailDeliversUncompressedUnicodeAndNUL(t *testing.T) {
	oldCompression := config.Compression
	config.Compression = 0
	t.Cleanup(func() { config.Compression = oldCompression })
	contents := make(chan string, 1)
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ TextBody string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		contents <- payload.TextBody
		w.WriteHeader(http.StatusOK)
	}))
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nمرحبا\x00after")
	record, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SimulateIncomingEmail(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test"); err != nil {
		t.Fatal(err)
	}
	Start()
	select {
	case body := <-contents:
		if body != "مرحبا\x00after" {
			t.Fatal("uncompressed incoming message body changed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("uncompressed incoming message did not reach the receiver")
	}
	fixture.waitState(t, record, "completed")
}
