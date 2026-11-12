package server

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCaptureAssertionRejectsAmbiguousRecordResponses(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	const marker = "synthetic-private-654321"
	secret := "mpt_synthetic." + strings.Repeat("A", 43)
	valid := `{"ID":"expected","Subject":"subject","Text":"` + marker + `","Body":"` + marker + `","To":[],"Method":"POST","Path":"/synthetic"}`
	for _, channel := range []struct{ kind, expectation string }{
		{"messages", "MESSAGEPIT_EXPECT_EMAIL_BODY=" + marker},
		{"sms", "MESSAGEPIT_EXPECT_SMS_BODY=" + marker},
		{"webhooks", "MESSAGEPIT_EXPECT_WEBHOOK_BODY=" + marker},
	} {
		for _, tc := range []struct {
			name, body, want, diagnostic string
			status                       int
		}{
			{"valid", valid, "pass", "", http.StatusOK},
			{"wrong ID", strings.Replace(valid, `"expected"`, `"different"`, 1), "error", "Unable to inspect", http.StatusOK},
			{"missing ID", strings.Replace(valid, `"ID":"expected",`, "", 1), "error", "Unable to inspect", http.StatusOK},
			{"two valid documents", valid + " " + valid, "error", "Unable to inspect", http.StatusOK},
			{"invalid then valid", `{"other":"value"} ` + valid, "error", "Unable to inspect", http.StatusOK},
			{"malformed trailing document", valid + " {", "error", "Unable to inspect", http.StatusOK},
			{"nonmatching", strings.ReplaceAll(valid, marker, "other"), "failure", "Timed out", http.StatusOK},
			{"deleted", "", "failure", "Timed out", http.StatusNotFound},
		} {
			t.Run(channel.kind+"/"+tc.name, func(t *testing.T) {
				app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case strings.HasSuffix(r.URL.Path, "/correlations/fixture"):
						_, _ = fmt.Fprintf(w, `{"records":[{"kind":%q,"id":"expected"}],"next_cursor":""}`, channel.kind)
					case strings.HasSuffix(r.URL.Path, "/"+channel.kind+"/expected"):
						w.WriteHeader(tc.status)
						_, _ = w.Write([]byte(tc.body))
					default:
						http.NotFound(w, r)
					}
				}))
				defer app.Close()
				report := filepath.Join(t.TempDir(), "capture.xml")
				command := assertionCommand(app.URL, "fixture", "fixture", secret, report, "MESSAGEPIT_EXPECT_EMAILS=0", channel.expectation)
				output, err := command.CombinedOutput()
				if (err == nil) != (tc.want == "pass") || (tc.diagnostic != "" && !bytes.Contains(output, []byte(tc.diagnostic))) {
					t.Errorf("unexpected assertion outcome: %s %v", output, err)
				}
				data := checkAssertionReport(t, report, tc.want, "")
				if bytes.Contains(output, []byte(marker)) || bytes.Contains(data, []byte(marker)) || bytes.Contains(output, []byte(secret)) || bytes.Contains(data, []byte(secret)) {
					t.Error("assertion output or report disclosed synthetic private data")
				}
			})
		}
	}
}

func TestCaptureAssertionRejectsAmbiguousObservationResponses(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	const valid = `{"id":"observation","expires_at":123,"email":false,"sms":false,"webhooks":false}`
	secret := "mpt_synthetic." + strings.Repeat("A", 43)
	for _, tc := range []struct {
		name, create, read, want, diagnostic string
		wantCleanup                          bool
	}{
		{"valid", valid, valid, "pass", "", true},
		{"duplicate create", valid + " " + valid, valid, "error", "Unable to start", false},
		{"duplicate read", valid, valid + " " + valid, "error", "Unable to query", true},
		{"invalid then valid", valid, `{"id":"other"} ` + valid, "error", "Unable to query", true},
		{"wrong ID then valid", valid, strings.Replace(valid, `"observation"`, `"other"`, 1) + " " + valid, "error", "Unable to query", true},
		{"invalid flags then valid", valid, strings.Replace(valid, `"sms":false`, `"sms":"false"`, 1) + " " + valid, "error", "Unable to query", true},
		{"forbidden then clear", valid, strings.Replace(valid, `"sms":false`, `"sms":true`, 1) + " " + valid, "error", "Unable to query", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/observations") && r.Method == http.MethodPost:
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(tc.create))
				case strings.HasSuffix(r.URL.Path, "/observations/observation") && r.Method == http.MethodDelete:
					deletes.Add(1)
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/observations/observation") && r.Method == http.MethodGet:
					_, _ = w.Write([]byte(tc.read))
				case strings.HasSuffix(r.URL.Path, "/correlations/fixture"):
					_, _ = w.Write([]byte(`{"records":[],"next_cursor":""}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer app.Close()
			report := filepath.Join(t.TempDir(), "capture.xml")
			command := assertionCommand(app.URL, "fixture", "fixture", secret, report, "MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_SMS=1")
			output, err := command.CombinedOutput()
			if (err == nil) != (tc.want == "pass") || (tc.diagnostic != "" && !bytes.Contains(output, []byte(tc.diagnostic))) {
				t.Errorf("unexpected assertion outcome: %s %v", output, err)
			}
			checkAssertionReport(t, report, tc.want, "")
			if (deletes.Load() > 0) != tc.wantCleanup {
				t.Errorf("observation cleanup attempts: %d", deletes.Load())
			}
			if bytes.Contains(output, []byte(secret)) {
				t.Error("assertion output disclosed a synthetic credential")
			}
		})
	}
}
