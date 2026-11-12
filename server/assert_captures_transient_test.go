package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// The capture is committed and deleted after the first index snapshot, but
// before that response reaches the helper. Polling snapshots alone misses it.
func TestCaptureAssertionRejectsTransientForbiddenCaptures(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to test the capture assertion script", tool)
		}
	}
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Transient assertions")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environments: %+v, %v", envs, err)
	}
	env := envs[0].ID
	_, secret, err := storage.IssueServiceToken(ctx, env, "CI viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const privateBody = "Synthetic code 927364"
	router := apiRoutes()
	for _, tc := range []struct{ kind, flag, label string }{
		{"email", "MESSAGEPIT_EXPECT_NO_EMAILS=1", "email"},
		{"sms", "MESSAGEPIT_EXPECT_NO_SMS=1", "sms"},
		{"webhook", "MESSAGEPIT_EXPECT_NO_WEBHOOKS=1", "webhooks"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			correlation := "transient-forbidden-" + tc.kind
			var once sync.Once
			fixtureResult := make(chan error, 1)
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
				r = r.WithContext(websession.WithServicePrincipal(r.Context(), principal))
				if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/correlations/"+correlation) {
					recorder := httptest.NewRecorder()
					router.ServeHTTP(recorder, r)
					once.Do(func() {
						var id string
						var err error
						switch tc.kind {
						case "email":
							message := []byte("From: a@example.test\r\nTo: b@example.test\r\nX-MessagePit-Correlation-ID: " + correlation + "\r\n\r\n" + privateBody)
							id, err = storage.StoreInEnvironment(ctx, env, &message, nil)
						case "sms":
							id, err = storage.StoreSMSInEnvironment(ctx, env, "+155501", "+155502", privateBody, "account", correlation)
						case "webhook":
							id, err = storage.StoreWebhookInEnvironment(ctx, env, "POST", "/", "", map[string][]string{storage.CorrelationHeader: {correlation}}, []byte(privateBody), "text/plain", "")
						}
						if err == nil {
							err = storage.DeleteEnvironmentRecord(ctx, tc.kind, id, env)
						}
						fixtureResult <- err
					})
					for name, values := range recorder.Header() {
						for _, value := range values {
							w.Header().Add(name, value)
						}
					}
					w.WriteHeader(recorder.Code)
					_, _ = w.Write(recorder.Body.Bytes())
					return
				}
				router.ServeHTTP(w, r)
			}))
			defer app.Close()

			command := exec.Command("bash", "../scripts/assert-captures.sh")
			for _, value := range os.Environ() {
				if !strings.HasPrefix(value, "MESSAGEPIT_") {
					command.Env = append(command.Env, value)
				}
			}
			command.Env = append(command.Env,
				"MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID="+env,
				"MESSAGEPIT_TOKEN="+secret, "MESSAGEPIT_CORRELATION_ID="+correlation,
				"MESSAGEPIT_EXPECT_EMAILS=0", tc.flag, "MESSAGEPIT_WAIT_SECONDS=1")
			out, runErr := command.CombinedOutput()
			select {
			case err := <-fixtureResult:
				if err != nil {
					t.Fatalf("create and delete fixture: %v", err)
				}
			default:
				t.Fatal("helper did not take the first correlation snapshot")
			}
			if strings.Contains(string(out), secret) || strings.Contains(string(out), privateBody) || strings.Contains(string(out), "927364") {
				t.Fatal("assertion output exposed a credential or captured content")
			}
			if runErr == nil || !strings.Contains(string(out), "Unexpected captures in forbidden channels: "+tc.label) {
				t.Fatalf("transient forbidden capture was not reported: %s %v", out, runErr)
			}
		})
	}
}
