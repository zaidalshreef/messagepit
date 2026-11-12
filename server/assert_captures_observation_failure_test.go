package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCaptureAssertionFailsClosedWhenObservationIsUnavailable(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	for _, tc := range []struct {
		name, expected                         string
		postStatus, missingAtGet, deleteStatus int
		malformed                              bool
		wantCleanup                            bool
	}{
		{name: "older server", postStatus: 404, expected: "Unable to start"},
		{name: "missing before polling", postStatus: 201, missingAtGet: 1, deleteStatus: 204, expected: "Unable to query", wantCleanup: true},
		{name: "missing at final read", postStatus: 201, missingAtGet: 2, deleteStatus: 204, expected: "Unable to query", wantCleanup: true},
		{name: "malformed response", postStatus: 201, malformed: true, deleteStatus: 204, expected: "Unable to query", wantCleanup: true},
		{name: "cleanup failure", postStatus: 201, deleteStatus: 500, expected: "Unable to clean up", wantCleanup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gets, deletes atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/observations") && r.Method == http.MethodPost {
					w.WriteHeader(tc.postStatus)
					if tc.postStatus == 201 {
						sms := any(false)
						if tc.malformed {
							sms = "false"
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": false, "sms": sms, "webhooks": false})
					}
					return
				}
				if strings.HasSuffix(r.URL.Path, "/observations/fixture-id") {
					if r.Method == http.MethodDelete {
						deletes.Add(1)
						w.WriteHeader(tc.deleteStatus)
						return
					}
					if r.Method == http.MethodGet {
						if gets.Add(1) == int32(tc.missingAtGet) {
							w.WriteHeader(http.StatusNotFound)
							return
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": false, "sms": false, "webhooks": false})
						return
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"records": []any{}, "next_cursor": ""})
			}))
			defer app.Close()
			secret := "mpt_synthetic." + strings.Repeat("A", 43)
			command := exec.Command("bash", "../scripts/assert-captures.sh")
			for _, value := range os.Environ() {
				if !strings.HasPrefix(value, "MESSAGEPIT_") {
					command.Env = append(command.Env, value)
				}
			}
			command.Env = append(command.Env, "MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID=fixture", "MESSAGEPIT_TOKEN="+secret,
				"MESSAGEPIT_CORRELATION_ID=fixture", "MESSAGEPIT_WAIT_SECONDS=0", "MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_SMS=1")
			out, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.expected) || strings.Contains(string(out), secret) || strings.Contains(string(out), "assertions passed") {
				t.Fatalf("unsafe assertion outcome: %s %v", out, err)
			}
			if (deletes.Load() > 0) != tc.wantCleanup {
				t.Fatalf("cleanup attempts: %d", deletes.Load())
			}
		})
	}
}
