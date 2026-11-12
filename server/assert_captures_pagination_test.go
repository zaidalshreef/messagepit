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
	for range 110 {
		if _, err := storage.StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", "Synthetic SMS", "", "paged-assertions"); err != nil {
			t.Fatal(err)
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
		if strings.Contains(string(output), secret) || strings.Contains(string(output), "Synthetic body") {
			t.Fatal("assertion output exposed a credential or message content")
		}
		return string(output), err
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAIL_SUBJECT=Older expected email"); err != nil {
		t.Fatalf("older correlated email was missed: %s %v", out, err)
	}
	if out, err := run("MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_SMS=110"); err != nil {
		t.Fatalf("correlated count above 100 failed: %s %v", out, err)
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
	for _, tc := range []struct {
		name       string
		response   func(string) map[string]any
		expected   string
		wantOutput string
		wantOK     bool
	}{
		{
			name: "older server with complete short response", expected: "MESSAGEPIT_EXPECT_SMS=1", wantOK: true,
			response: func(string) map[string]any { return map[string]any{"records": records(0, 1)} },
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
			name: "invalid cursor", expected: "MESSAGEPIT_EXPECT_SMS=101", wantOutput: "Unable to query",
			response: func(string) map[string]any {
				return map[string]any{"records": records(0, 100), "next_cursor": "https://invalid.example/"}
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
			name: "scan safety limit", expected: "MESSAGEPIT_EXPECT_EMAILS=1", wantOutput: "Cannot complete",
			response: func(cursor string) map[string]any {
				page, _ := strconv.Atoi(strings.TrimPrefix(cursor, "p"))
				return map[string]any{"records": records(page*100, 100), "next_cursor": fmt.Sprintf("p%d", page+1)}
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
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		})
	}
}
