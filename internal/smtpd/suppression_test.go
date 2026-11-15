package smtpd

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/stats"
	"github.com/coreydaley/messagepit/internal/storage"
)

func suppressionFixture(t *testing.T, mode string) smtpScheduleFixture {
	t.Helper()
	f := newSMTPScheduleFixture(t, mode)
	if mode == "standalone" {
		return f
	}
	_, err := storage.ChangeEmailSuppressions(smtpAPIActor(f), f.environment, []string{"blind@example.test", "badr@example.test", "placeholder@example.test", `"User@tag"@example.test`}, false)
	if err != nil {
		t.Fatal(err)
	}
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "callbacks.json")
	policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, f.environment)
	if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	return f
}

func bypassFilter(enable any) map[string]any {
	return map[string]any{"filters": map[string]any{"bypass_list_management": map[string]any{"settings": map[string]any{"enable": enable}}}}
}

func assertSMTPReject(t *testing.T, err error) {
	t.Helper()
	if err == nil || err.Error() != "550 5.7.1 recipient suppressed in this local environment" {
		t.Fatalf("wanted suppression rejection, got %v", err)
	}
}

func TestScopedSMTPSuppressionEnvelopes(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := suppressionFixture(t, mode)
			due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
			_, err := f.send("")
			assertSMTPReject(t, err) // The second SMTP RCPT is a blind recipient.
			_, err = f.send("X-Mailgun-Drop-Message: yes\r\n")
			assertSMTPReject(t, err)
			defaultFilter := map[string]any{"filters": map[string]any{"bypass_list_management": map[string]any{"settings": map[string]any{}}}}
			_, err = f.send(smtpAPIHeader(t, defaultFilter))
			assertSMTPReject(t, err)
			_, err = f.send("X-Mailgun-Deliver-By: " + due + "\r\n")
			assertSMTPReject(t, err)
			_, err = sendSMTPAPI(t, f, []string{"good@example.test", `"User@tag"@EXAMPLE.test`}, "")
			assertSMTPReject(t, err)
			header := smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}})
			_, err = sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header)
			assertSMTPReject(t, err)
			header = smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}, "send_each_at": []int64{time.Now().Add(-time.Minute).Unix(), time.Now().Add(time.Hour).Unix()}})
			_, err = sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header)
			assertSMTPReject(t, err)
			_, err = sendSMTPRecipientVariables(t, f, smtpRecipientVariablesHeader(), []string{"alice@example.test", "badr@example.test"})
			assertSMTPReject(t, err)
			_, err = sendSMTPRecipientVariables(t, f, smtpRecipientVariablesHeader()+"X-Mailgun-Deliver-By: "+due+"\r\n", []string{"alice@example.test", "badr@example.test"})
			assertSMTPReject(t, err)
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 0 || len(smtpAPIMessages(t, f.environment)) != 0 {
				t.Fatalf("rejected DATA changed captures or queue: %v", err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var callbacks int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&callbacks); err != nil || callbacks != 0 {
				t.Fatalf("rejected DATA created %d callbacks: %v", callbacks, err)
			}
			other := f
			other.environment = f.other
			if mode == "local" {
				token, _, err := storage.IssueServiceToken(context.Background(), f.other, "other", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				other.token = &token
			}
			if _, err := sendSMTPAPI(t, other, []string{"badr@example.test"}, ""); err != nil {
				t.Fatalf("other environment was suppressed: %v", err)
			}
			if len(smtpAPIMessages(t, other.environment)) != 1 || len(smtpAPIMessages(t, f.environment)) != 0 {
				t.Fatal("SMTP captures crossed environment boundaries")
			}
			// The actual X-SMTPAPI routing list replaces the suppressed RCPT.
			header = smtpAPIHeader(t, map[string]any{"to": []string{"safe@example.test"}})
			if _, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header); err != nil {
				t.Fatalf("suppressed placeholder incorrectly blocked routed recipient: %v", err)
			}
			if _, err := storage.ChangeEmailSuppressions(smtpAPIActor(f), f.environment, []string{"blind@example.test"}, true); err != nil {
				t.Fatal(err)
			}
			if id, err := f.send(""); err != nil || id == "" {
				t.Fatalf("capture after removal did not recover: %v", err)
			}
			if id, err := f.send("X-Mailgun-Deliver-By: " + due + "\r\n"); err != nil || id == "" {
				t.Fatalf("scheduling after removal did not recover: %v", err)
			}
			queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || len(smtpAPIMessages(t, f.environment)) != 2 {
				t.Fatalf("recovered state has wrong counts: %v", err)
			}
		})
	}
}

func TestSMTPWorkspaceSuppressionBypass(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := suppressionFixture(t, mode)
			for _, enable := range []int{0, 1} {
				filter := bypassFilter(enable)
				_, err := f.send(smtpAPIHeader(t, filter))
				if enable == 0 {
					assertSMTPReject(t, err)
				} else if err != nil {
					t.Fatalf("ordinary bypass failed: %v", err)
				}
				filter["to"] = []string{"alice@example.test", "badr@example.test"}
				_, err = sendSMTPAPI(t, f, []string{"placeholder@example.test"}, smtpAPIHeader(t, filter))
				if enable == 0 {
					assertSMTPReject(t, err)
				} else if err != nil {
					t.Fatalf("expanded bypass failed: %v", err)
				}
				filter["send_each_at"] = []int64{time.Now().Add(-time.Minute).Unix(), time.Now().Add(time.Hour).Unix()}
				_, err = sendSMTPAPI(t, f, []string{"placeholder@example.test"}, smtpAPIHeader(t, filter))
				if enable == 0 {
					assertSMTPReject(t, err)
				} else if err != nil {
					t.Fatalf("mixed scheduled bypass failed: %v", err)
				}
				_, err = sendSMTPRecipientVariables(t, f, smtpRecipientVariablesHeader()+smtpAPIHeader(t, bypassFilter(enable)), []string{"alice@example.test", "badr@example.test"})
				if enable == 0 {
					assertSMTPReject(t, err)
				} else if err != nil {
					t.Fatalf("personalized bypass failed: %v", err)
				}
				due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
				_, err = f.send("X-Mailgun-Deliver-By: " + due + "\r\n" + smtpAPIHeader(t, bypassFilter(enable)))
				if enable == 0 {
					assertSMTPReject(t, err)
				} else if err != nil {
					t.Fatalf("scheduled bypass failed: %v", err)
				}
			}
			ordinaryFilters := bypassFilter(1)
			ordinaryFilters["filters"].(map[string]any)["footer"] = map[string]any{"settings": map[string]any{"enable": 1}}
			if _, err := f.send(smtpAPIHeader(t, ordinaryFilters)); err != nil {
				t.Fatalf("ordinary bypass with an unrelated filter changed behavior: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 2 || len(smtpAPIMessages(t, f.environment)) != 7 {
				t.Fatalf("bypass capture/queue count mismatch: %v", err)
			}
		})
	}
}

func TestSMTPBypassRejectsMalformedRecognizedSettings(t *testing.T) {
	f := suppressionFixture(t, "open")
	for name, header := range map[string]string{
		"null filter":         `{"filters":{"bypass_list_management":null}}`,
		"array filter":        `{"filters":{"bypass_list_management":[]}}`,
		"bad settings":        `{"filters":{"bypass_list_management":{"settings":null}}}`,
		"bool flag":           `{"filters":{"bypass_list_management":{"settings":{"enable":true}}}}`,
		"string flag":         `{"filters":{"bypass_list_management":{"settings":{"enable":"1"}}}}`,
		"invalid numeric":     `{"filters":{"bypass_list_management":{"settings":{"enable":2}}}}`,
		"duplicate flag":      `{"filters":{"bypass_list_management":{"settings":{"enable":1,"Enable":0}}}}`,
		"duplicate filter":    `{"filters":{"bypass_list_management":{},"Bypass_List_Management":{}}}`,
		"unknown setting":     `{"filters":{"bypass_list_management":{"settings":{"unknown":1}}}}`,
		"unknown expanded":    `{"to":["alice@example.test"],"filters":{"footer":{"settings":{"enable":1}}}}`,
		"unknown with bypass": `{"to":["alice@example.test"],"filters":{"bypass_list_management":{"settings":{"enable":1}},"footer":{"settings":{"enable":1}}}}`,
		"unknown scheduled":   fmt.Sprintf(`{"send_at":%d,"filters":{"footer":{"settings":{"enable":1}}}}`, time.Now().Add(time.Hour).Unix()),
	} {
		_, err := sendSMTPAPI(t, f, []string{"alice@example.test"}, "X-SMTPAPI: "+header+"\r\n")
		if err == nil || !strings.HasPrefix(err.Error(), "550 5.6.0 ") {
			t.Fatalf("%s returned %v", name, err)
		}
	}
	if len(smtpAPIMessages(t, f.environment)) != 0 {
		t.Fatal("invalid filter created a capture")
	}
	// An unrelated filter on an ordinary message was already allowed.
	if _, err := sendSMTPAPI(t, f, []string{"alice@example.test"}, smtpAPIHeader(t, map[string]any{"filters": map[string]any{"footer": map[string]any{"settings": map[string]any{"enable": 1}}}})); err != nil {
		t.Fatalf("ordinary unrelated filter changed behavior: %v", err)
	}
}

func TestSMTPStandaloneBypassRetainsPreviousBehavior(t *testing.T) {
	f := suppressionFixture(t, "standalone")
	malformed := `{"filters":{"bypass_list_management":{"settings":{"enable":"legacy"}}}}`
	if id, err := sendSMTPAPI(t, f, []string{"one@example.test"}, "X-SMTPAPI: "+malformed+"\r\n"); err != nil || id == "" {
		t.Fatalf("standalone ordinary filter changed: %v", err)
	}
	expanded := `{"to":["one@example.test"],"filters":{"bypass_list_management":{"settings":{"enable":1}}}}`
	if _, err := sendSMTPAPI(t, f, []string{"one@example.test"}, "X-SMTPAPI: "+expanded+"\r\n"); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("standalone expanded filter changed: %v", err)
	}
}

func TestSMTPAuthRevocationBeforeSuppressionCapture(t *testing.T) {
	for _, bypass := range []int{0, 1} {
		for _, scheduled := range []bool{false, true} {
			t.Run(fmt.Sprintf("bypass=%d/scheduled=%t", bypass, scheduled), func(t *testing.T) {
				f := suppressionFixture(t, "local")
				if err := storage.RevokeServiceToken(context.Background(), f.environment, f.token.ID); err != nil {
					t.Fatal(err)
				}
				header := smtpAPIHeader(t, bypassFilter(bypass))
				if scheduled {
					header += "X-Mailgun-Deliver-By: " + time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z) + "\r\n"
				}
				if _, err := f.send(header); err == nil || err.Error() == "550 5.7.1 recipient suppressed in this local environment" {
					t.Fatalf("revoked token accepted or saw suppression: %v", err)
				}
				queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
				if err != nil || len(queued) != 0 || len(smtpAPIMessages(t, f.environment)) != 0 {
					t.Fatalf("revoked token changed state: %v", err)
				}
			})
		}
	}
}

func TestSMTPSuppressionDATARecoveryAndRejectionStat(t *testing.T) {
	f := suppressionFixture(t, "open")
	before := stats.Load(false).RuntimeStats.SMTPRejected
	srv := &Server{DisableReverseDNS: true, MsgIDHandler: func(origin net.Addr, from string, to []string, data []byte, username *string) (string, error) {
		return saveToDatabase(origin, from, to, data, username, f.environment, nil)
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	body := "From: sender@example.test\r\nTo: visible@example.test\r\nSubject: Synthetic\r\n\r\nBody"
	if reply := c.mail("sender@example.test", "blind@example.test", body, "550"); reply != "550 5.7.1 recipient suppressed in this local environment" {
		t.Fatalf("suppression reply was %q", reply)
	}
	c.command("RCPT TO:<leak@example.test>", "503")
	if _, err := storage.ChangeEmailSuppressions(smtpAPIActor(f), f.environment, []string{"blind@example.test"}, true); err != nil {
		t.Fatal(err)
	}
	c.mail("sender@example.test", "blind@example.test", body, "250")
	c.command("QUIT", "221")
	if got := stats.Load(false).RuntimeStats.SMTPRejected; got != before+1 {
		t.Fatalf("rejection counter moved from %d to %d", before, got)
	}
	if len(smtpAPIMessages(t, f.environment)) != 1 {
		t.Fatal("SMTP session retry did not capture exactly once")
	}
}
