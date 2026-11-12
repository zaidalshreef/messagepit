package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCaptureAssertionScriptFindsOlderCorrelatedRecords(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to test the capture assertion script", tool)
		}
	}
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Paged assertions")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"A", "B"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("project environment: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	_, secret, err := storage.IssueServiceToken(ctx, environments[0], "CI viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	storeEmail := func(environment, subject string) {
		t.Helper()
		message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: " + subject + "\r\nX-MessagePit-Correlation-ID: paged-assertions\r\n\r\nSynthetic body\r\n")
		if _, err := storage.StoreInEnvironment(ctx, environment, &message, nil); err != nil {
			t.Fatal(err)
		}
	}
	storeEmail(environments[0], "Older expected email")
	storeEmail(environments[1], "Other project only")
	time.Sleep(20 * time.Millisecond)
	for index := range 1105 {
		body := "Synthetic SMS"
		if index == 984 {
			body = "Unique older matching SMS"
		}
		if _, err := storage.StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", body, "", "paged-assertions"); err != nil {
			t.Fatal(err)
		}
		if index == 984 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	router := apiRoutes()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		token, err := storage.AuthenticateServiceToken(r.Context(), value)
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		principal := websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
		router.ServeHTTP(w, r.WithContext(websession.WithServicePrincipal(r.Context(), principal)))
	}))
	defer app.Close()
	run := func(extra ...string) (string, error) {
		t.Helper()
		command := exec.Command("bash", "../scripts/assert-captures.sh")
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "MESSAGEPIT_") {
				command.Env = append(command.Env, value)
			}
		}
		command.Env = append(command.Env,
			"MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID="+environments[0],
			"MESSAGEPIT_CORRELATION_ID=paged-assertions", "MESSAGEPIT_TOKEN="+secret, "MESSAGEPIT_WAIT_SECONDS=0")
		command.Env = append(command.Env, extra...)
		output, err := command.CombinedOutput()
		if strings.Contains(string(output), secret) || strings.Contains(string(output), "Synthetic body") || strings.Contains(string(output), "Unique older matching SMS") {
			t.Fatal("assertion output exposed a credential or message content")
		}
		return string(output), err
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAIL_SUBJECT=Older expected email"); err != nil {
		t.Fatalf("older correlated email was missed: %s %v", out, err)
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_SMS=1105"); err != nil {
		t.Fatalf("correlated count above 1,000 failed: %s %v", out, err)
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_SMS_BODY=Unique older matching SMS"); err != nil {
		t.Fatalf("older filtered SMS was missed: %s %v", out, err)
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAIL_SUBJECT=Other project only"); err == nil {
		t.Fatalf("assertion used another project's capture: %s", out)
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_EMAILS=1"); err == nil {
		t.Fatalf("absence assertion ignored an older email: %s", out)
	}
}

func TestCaptureAssertionPaginationHandlesIncompleteResponses(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to test the capture assertion script", tool)
		}
	}
	records := func(start, count int) []storage.CorrelatedRecord {
		items := make([]storage.CorrelatedRecord, 0, count)
		for index := start; index < start+count; index++ {
			items = append(items, storage.CorrelatedRecord{Kind: "sms", ID: fmt.Sprintf("sms%d", index)})
		}
		return items
	}
	var cyclingPages atomic.Int32
	for _, tc := range []struct {
		name        string
		response    func(string) map[string]any
		rawResponse string
		expected    string
		wantOutput  string
		wantOK      bool
		maxRequests int32
		noRequests  bool
	}{
		{
			name: "excessive expected count", expected: "MESSAGEPIT_EXPECT_SMS=1000001", wantOutput: "1000000", noRequests: true,
			response: func(string) map[string]any { return map[string]any{"records": records(0, 1)} },
		},
		{
			name: "older server with complete short response", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOK: true,
			response: func(string) map[string]any { return map[string]any{"records": records(0, 1)} },
		},
		{
			name: "distinct encoded IDs", expected: "MESSAGEPIT_EXPECT_SMS=4", wantOK: true,
			response: func(string) map[string]any {
				return map[string]any{"records": []storage.CorrelatedRecord{
					{Kind: "sms", ID: "a-b"}, {Kind: "sms", ID: "a_db"},
					{Kind: "sms", ID: "a_b"}, {Kind: "sms", ID: "a_ud"},
				}, "next_cursor": ""}
			},
		},
		{
			name: "multiple JSON documents", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOutput: "Unable to query",
			rawResponse: `{"records":[{"kind":"sms","id":"one"}],"next_cursor":""} {"records":[{"kind":"sms","id":"two"}],"next_cursor":""}`,
		},
		{
			name: "older server with full response", expected: "MESSAGEPIT_EXPECT_SMS=101", wantOutput: "Cannot complete",
			response: func(string) map[string]any { return map[string]any{"records": records(0, 100)} },
		},
		{
			name: "older server with satisfied positive expectation", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOK: true,
			response: func(string) map[string]any { return map[string]any{"records": records(0, 100)} },
		},
		{
			name: "satisfied positive expectation stops paging", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOK: true, maxRequests: 1,
			response: func(string) map[string]any { return map[string]any{"records": records(0, 100), "next_cursor": "page1"} },
		},
		{
			name: "invalid cursor", expected: "MESSAGEPIT_EXPECT_SMS=101", wantOutput: "Unable to query",
			response: func(string) map[string]any {
				return map[string]any{"records": records(0, 100), "next_cursor": "https://invalid.example/"}
			},
		},
		{
			name: "invalid cursor with satisfied count", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOutput: "Unable to query",
			response: func(string) map[string]any {
				return map[string]any{"records": records(0, 100), "next_cursor": "https://invalid.example/"}
			},
		},
		{
			name: "duplicate in a satisfied page", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOutput: "Unable to query",
			response: func(string) map[string]any {
				return map[string]any{"records": []storage.CorrelatedRecord{{Kind: "sms", ID: "same"}, {Kind: "sms", ID: "same"}}, "next_cursor": ""}
			},
		},
		{
			name: "duplicate across pages", expected: "MESSAGEPIT_EXPECT_SMS=101", wantOutput: "Unable to query",
			response: func(cursor string) map[string]any {
				if cursor == "" {
					return map[string]any{"records": records(0, 100), "next_cursor": "page1"}
				}
				return map[string]any{"records": records(0, 1), "next_cursor": ""}
			},
		},
		{
			name: "short page with continuation", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOutput: "Unable to query",
			response: func(string) map[string]any { return map[string]any{"records": records(0, 1), "next_cursor": "page1"} },
		},
		{
			name: "repeated cursor", expected: "MESSAGEPIT_EXPECT_SMS=201", wantOutput: "Unable to query",
			response: func(cursor string) map[string]any {
				if cursor == "" {
					return map[string]any{"records": records(0, 100), "next_cursor": "page1"}
				}
				return map[string]any{"records": records(100, 100), "next_cursor": "page1"}
			},
		},
		{
			name: "scan deadline", expected: "MESSAGEPIT_EXPECT_EMAILS=1", wantOutput: "Cannot complete",
			response: func(cursor string) map[string]any {
				page, _ := strconv.Atoi(strings.TrimPrefix(cursor, "p"))
				return map[string]any{"records": records(page*100, 100), "next_cursor": fmt.Sprintf("p%d", page+1)}
			},
		},
		{
			name: "non-adjacent cursor cycle", expected: "MESSAGEPIT_EXPECT_EMAILS=1", wantOutput: "Unable to query", maxRequests: 3,
			response: func(cursor string) map[string]any {
				page := int(cyclingPages.Add(1)) - 1
				next := "p1"
				if cursor == "p1" {
					next = "p2"
				}
				return map[string]any{"records": records(page*100, 100), "next_cursor": next}
			},
		},
		{
			name: "positive count at scan limit", expected: "MESSAGEPIT_EXPECT_SMS=1000", wantOK: true,
			response: func(cursor string) map[string]any {
				page, _ := strconv.Atoi(strings.TrimPrefix(cursor, "p"))
				return map[string]any{"records": records(page*100, 100), "next_cursor": fmt.Sprintf("p%d", page+1)}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if tc.rawResponse != "" {
					_, _ = w.Write([]byte(tc.rawResponse))
					return
				}
				_ = json.NewEncoder(w).Encode(tc.response(r.URL.Query().Get("cursor")))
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
				"MESSAGEPIT_CORRELATION_ID=fixture", "MESSAGEPIT_WAIT_SECONDS=0", "MESSAGEPIT_EXPECT_EMAILS=0", tc.expected)
			output, err := command.CombinedOutput()
			if strings.Contains(string(output), secret) || (err == nil) != tc.wantOK || (tc.wantOutput != "" && !strings.Contains(string(output), tc.wantOutput)) {
				t.Fatalf("unexpected assertion outcome: %s %v", output, err)
			}
			if tc.maxRequests > 0 && requests.Load() > tc.maxRequests {
				t.Fatalf("made %d page requests, maximum %d", requests.Load(), tc.maxRequests)
			}
			if tc.noRequests && requests.Load() != 0 {
				t.Fatalf("invalid request made %d page requests", requests.Load())
			}
		})
	}
}

func TestCaptureAssertionDoesNotExportPrivateState(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to test the capture assertion script", tool)
		}
	}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	wrapper := "#!/bin/sh\nif env | grep -qE '^(mim_assert_seen_|MESSAGEPIT_TOKEN=|token=)'; then exit 99; fi\nexec \"$REAL_CURL\" \"$@\"\n"
	if err := os.WriteFile(directory+"/curl", []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	secret := "mpt_synthetic." + strings.Repeat("A", 43)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		start, count, next := 0, 100, "page1"
		if r.URL.Query().Get("cursor") != "" {
			start, count, next = 100, 1, ""
		}
		items := make([]storage.CorrelatedRecord, 0, count)
		for index := start; index < start+count; index++ {
			items = append(items, storage.CorrelatedRecord{Kind: "sms", ID: fmt.Sprintf("sms%d", index)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"records": items, "next_cursor": next})
	}))
	defer app.Close()
	command := exec.Command("bash", "../scripts/assert-captures.sh")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "MESSAGEPIT_") && !strings.HasPrefix(value, "SHELLOPTS=") &&
			!strings.HasPrefix(value, "PATH=") && !strings.HasPrefix(value, "REAL_CURL=") && !strings.HasPrefix(value, "token=") {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, "PATH="+directory+":"+os.Getenv("PATH"), "REAL_CURL="+curl,
		"SHELLOPTS=allexport", "token=synthetic-old-value", "MESSAGEPIT_TOKEN="+secret, "MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID=fixture",
		"MESSAGEPIT_CORRELATION_ID=fixture", "MESSAGEPIT_WAIT_SECONDS=0", "MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_SMS=101")
	if output, err := command.CombinedOutput(); err != nil {
		if strings.Contains(string(output), secret) {
			t.Fatal("capture assertion output exposed a credential")
		}
		t.Fatalf("capture assertion exposed private process state or failed: %s %v", output, err)
	}
}
