package server

import (
	"bytes"
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCaptureAssertionSupportsOpenWorkspaceAndHTTP(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	oldOpen, oldLocal, oldDB := config.OpenWorkspace, config.LocalAuth, config.Database
	config.OpenWorkspace, config.LocalAuth = true, false
	t.Cleanup(func() { config.OpenWorkspace, config.LocalAuth, config.Database = oldOpen, oldLocal, oldDB })
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Open assertions")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	env := environments[0].ID
	const correlation = "open-ci-flow"
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: open-ci-marker\r\nX-MessagePit-Correlation-ID: " + correlation + "\r\n\r\nSynthetic email")
	if _, err := storage.StoreInEnvironment(ctx, env, &message, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, env, "a", "b", "Synthetic SMS", "", correlation); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", map[string][]string{storage.CorrelationHeader: {correlation}}, []byte("Synthetic hook"), "text/plain", ""); err != nil {
		t.Fatal(err)
	}
	_, token, err := storage.IssueServiceToken(ctx, env, "CI viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	openHandler := websession.NewOpen("/").WrapOpen(router)
	var requests, credentials, deletes atomic.Int32
	openApp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			credentials.Add(1)
		}
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/observations/") {
			deletes.Add(1)
		}
		openHandler.ServeHTTP(w, r)
	}))
	defer openApp.Close()
	protected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		stored, err := storage.AuthenticateServiceToken(r.Context(), value)
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		principal := websession.ServicePrincipal{ID: stored.ID, EnvironmentID: stored.EnvironmentID, Role: stored.Role}
		router.ServeHTTP(w, r.WithContext(websession.WithServicePrincipal(r.Context(), principal)))
	}))
	defer protected.Close()
	run := func(address string, extra ...string) (string, error) {
		t.Helper()
		command := exec.Command("bash", "../scripts/assert-captures.sh")
		for _, item := range os.Environ() {
			name, _, _ := strings.Cut(item, "=")
			if !strings.HasPrefix(name, "MESSAGEPIT_") && !strings.Contains(strings.ToLower(name), "_proxy") && name != "CURL_CA_BUNDLE" {
				command.Env = append(command.Env, item)
			}
		}
		command.Env = append(command.Env, "MESSAGEPIT_URL="+address, "MESSAGEPIT_ENVIRONMENT_ID="+env,
			"MESSAGEPIT_CORRELATION_ID="+correlation, "MESSAGEPIT_WAIT_SECONDS=0",
			"MESSAGEPIT_EXPECT_EMAILS=1", "MESSAGEPIT_EXPECT_SMS=1", "MESSAGEPIT_EXPECT_WEBHOOKS=1")
		command.Env = append(command.Env, extra...)
		output, err := command.CombinedOutput()
		if strings.Contains(string(output), token) || strings.Contains(string(output), "Synthetic SMS") {
			t.Fatal("assertion output exposed a credential or captured content")
		}
		return string(output), err
	}
	report := filepath.Join(t.TempDir(), "open.xml")
	if output, err := run(openApp.URL, "MESSAGEPIT_JUNIT_REPORT="+report, "MESSAGEPIT_EXPECT_SMS_BODY=Synthetic SMS"); err != nil {
		t.Fatalf("credential-free assertion failed: %s %v", output, err)
	}
	checkAssertionReport(t, report, "pass", "")
	if credentials.Load() != 0 {
		t.Fatal("credential-free requests sent an Authorization header")
	}
	if output, err := run(openApp.URL, "MESSAGEPIT_CORRELATION_ID=empty-run", "MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_SMS=0", "MESSAGEPIT_EXPECT_WEBHOOKS=0", "MESSAGEPIT_EXPECT_NO_SMS=1"); err != nil {
		t.Fatalf("open absence assertion failed: %s %v", output, err)
	}
	if deletes.Load() != 1 {
		t.Fatalf("open observation cleanup attempts: %d", deletes.Load())
	}
	if output, err := run(protected.URL); err == nil || !strings.Contains(output, "Unable to query") {
		t.Fatalf("protected workspace accepted no credential: %s %v", output, err)
	}
	if output, err := run(protected.URL, "MESSAGEPIT_TOKEN="+token); err != nil {
		t.Fatalf("authenticated assertion failed: %s %v", output, err)
	}
	remote := "http://devlab.invalid:8025"
	if output, err := run(remote, "http_proxy="+openApp.URL); err != nil {
		t.Fatalf("remote open HTTP failed: %s %v", output, err)
	}
	before := requests.Load()
	if output, err := run(remote, "MESSAGEPIT_TOKEN="+token, "http_proxy="+protected.URL); err == nil || !strings.Contains(output, "MESSAGEPIT_ALLOW_INSECURE_HTTP") {
		t.Fatalf("remote HTTP credential lacked explicit consent: %s %v", output, err)
	}
	if requests.Load() != before {
		t.Fatal("remote plaintext credential was sent before consent")
	}
	if output, err := run(remote, "MESSAGEPIT_TOKEN="+token, "MESSAGEPIT_ALLOW_INSECURE_HTTP=1", "http_proxy="+protected.URL); err != nil {
		t.Fatalf("explicit remote HTTP credential failed: %s %v", output, err)
	}
	for _, extra := range [][]string{
		{"MESSAGEPIT_TOKEN=malformed"},
		{"MESSAGEPIT_ALLOW_INSECURE_HTTP=unexpected"},
		{"MESSAGEPIT_URL=http://127.0.0.1:80@example.test"},
	} {
		before := requests.Load()
		if output, err := run(openApp.URL, extra...); err == nil {
			t.Fatalf("invalid input was accepted: %s", output)
		}
		if requests.Load() != before {
			t.Fatal("invalid input caused a request")
		}
	}
	tlsApp := httptest.NewTLSServer(openHandler)
	defer tlsApp.Close()
	if output, err := run(tlsApp.URL, "MESSAGEPIT_ALLOW_INSECURE_HTTP=1"); err == nil || !strings.Contains(output, "curl: (60)") {
		t.Fatalf("untrusted HTTPS certificate was accepted: %s %v", output, err)
	}
	ca := filepath.Join(t.TempDir(), "test-cert.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsApp.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := run(tlsApp.URL, "CURL_CA_BUNDLE="+ca); err != nil {
		t.Fatalf("trusted HTTPS assertion failed: %s %v", output, err)
	}
}

func TestCaptureAssertionOpenWorkspaceCleansUpAfterTermination(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	oldOpen, oldLocal, oldDB := config.OpenWorkspace, config.LocalAuth, config.Database
	config.OpenWorkspace, config.LocalAuth = true, false
	t.Cleanup(func() { config.OpenWorkspace, config.LocalAuth, config.Database = oldOpen, oldLocal, oldDB })
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Open cancellation")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	started := make(chan struct{})
	var once sync.Once
	var deletes atomic.Int32
	handler := websession.NewOpen("/").WrapOpen(apiRoutes())
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/correlations/") && !strings.Contains(r.URL.Path, "/observations/") {
			once.Do(func() { close(started) })
		}
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/observations/") {
			deletes.Add(1)
		}
		handler.ServeHTTP(w, r)
	}))
	defer app.Close()
	report := filepath.Join(t.TempDir(), "open-termination.xml")
	command := exec.Command("bash", "../scripts/assert-captures.sh")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "MESSAGEPIT_") {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, "MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID="+environments[0].ID,
		"MESSAGEPIT_CORRELATION_ID=open-cancel", "MESSAGEPIT_WAIT_SECONDS=30", "MESSAGEPIT_EXPECT_EMAILS=0",
		"MESSAGEPIT_EXPECT_NO_SMS=1", "MESSAGEPIT_JUNIT_REPORT="+report)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = command.Process.Kill() })
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("assertion did not start polling")
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	select {
	case err := <-finished:
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 143 {
			t.Fatalf("unexpected termination status: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("terminated assertion did not finish")
	}
	if deletes.Load() != 1 || strings.Contains(output.String(), "assertions passed") {
		t.Fatalf("termination did not clean up the observation: %d", deletes.Load())
	}
	checkAssertionReport(t, report, "error", "")
}
