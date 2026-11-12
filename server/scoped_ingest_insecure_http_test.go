package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/oursms"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/gorilla/mux"
)

func TestScopedIngestOptionalRemoteHTTP(t *testing.T) {
	setup()
	defer storage.Close()
	previousLocal, previousHTTP := config.LocalAuth, config.AllowInsecureHTTP
	config.LocalAuth, config.AllowInsecureHTTP = true, false
	t.Cleanup(func() { config.LocalAuth, config.AllowInsecureHTTP = previousLocal, previousHTTP })
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Remote HTTP")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	env := environments[0].ID
	_, secret, err := storage.IssueServiceToken(ctx, env, "Test", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	type adapter struct {
		name, path, body, contentType string
		handler                       http.HandlerFunc
		basic                         bool
		want                          int
	}
	adapters := []adapter{
		{"sendgrid", "/v3/mail/send", `{"from":{"email":"from@example.test"},"subject":"HTTP test","personalizations":[{"to":[{"email":"to@example.test"}]}],"content":[{"type":"text/plain","value":"test"}]}`, "application/json", sendgrid.CreateMessage, false, http.StatusAccepted},
		{"twilio", "/2010-04-01/Accounts/ACtest/Messages.json", url.Values{"From": {"a"}, "To": {"b"}, "Body": {"HTTP test"}}.Encode(), "application/x-www-form-urlencoded", twilio.CreateMessage, true, http.StatusCreated},
		{"oursms", "/msgs/sms", `{"src":"a","dests":["b"],"body":"HTTP test"}`, "application/json", oursms.CreateMessage, false, http.StatusAccepted},
		{"webhook", "/capture", "HTTP test", "text/plain", webhookd.CaptureHandler, false, http.StatusOK},
	}
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			call := func(credential string) int {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, a.path, strings.NewReader(a.body))
				r.RemoteAddr = "192.0.2.10:1234"
				r.Header.Set("Content-Type", a.contentType)
				if a.basic {
					r.SetBasicAuth("ACtest", credential)
					r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACtest"})
				} else if credential != "" {
					r.Header.Set("Authorization", "Bearer "+credential)
				}
				w := httptest.NewRecorder()
				a.handler(w, r)
				return w.Code
			}
			config.AllowInsecureHTTP = false
			if got := call(secret); got != http.StatusUnauthorized {
				t.Fatalf("remote HTTP was accepted by default: %d", got)
			}
			config.AllowInsecureHTTP = true
			for _, invalid := range []string{"", "invalid"} {
				if got := call(invalid); got != http.StatusUnauthorized {
					t.Errorf("invalid credential returned %d", got)
				}
			}
			if got := call(secret); got != a.want {
				t.Errorf("enabled remote HTTP returned %d, want %d", got, a.want)
			}
		})
	}
	emails, e1 := storage.ListEnvironmentMessages(env, 0, 0, 10)
	sms, e2 := storage.ListEnvironmentSMS(env, 0, 10)
	hooks, e3 := storage.ListEnvironmentWebhooks(env, 0, 10)
	if e1 != nil || e2 != nil || e3 != nil || len(emails) != 1 || len(sms) != 2 || len(hooks) != 1 {
		t.Fatalf("captured records: email=%d sms=%d webhook=%d errors=%v %v %v", len(emails), len(sms), len(hooks), e1, e2, e3)
	}
}
