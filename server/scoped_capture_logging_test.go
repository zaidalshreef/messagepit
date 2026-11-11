package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
)

func TestScopedProviderLogsOmitMessageDetails(t *testing.T) {
	setup()
	defer storage.Close()
	previousLocal := config.LocalAuth
	config.LocalAuth = true
	defer func() { config.LocalAuth = previousLocal }()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Log test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Log test")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("project fixture has no default environment")
	}
	_, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "Log test", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	log := logger.Log()
	previousLevel, previousOutput := log.GetLevel(), log.Out
	log.SetOutput(&logs)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetLevel(previousLevel); log.SetOutput(previousOutput) }()

	mail := `{"from":{"email":"sender@example.test"},"subject":"synthetic","personalizations":[{"to":[{"email":"private-mail-recipient@example.test"}]}],"content":[{"type":"text/plain","value":"synthetic"}]}`
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(mail))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	sendgrid.CreateMessage(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("scoped SendGrid capture returned %d", w.Code)
	}

	form := url.Values{"From": {"+15551239876"}, "To": {"+15005550001"}, "Body": {"synthetic"}}.Encode()
	r = httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACtest/Messages.json", strings.NewReader(form))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth("ACtest", secret)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACtest"})
	w = httptest.NewRecorder()
	twilio.CreateMessage(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("simulated SMS rejection returned %d", w.Code)
	}
	for _, sensitive := range []string{"private-mail-recipient", "+15551239876", "+15005550001", secret} {
		if strings.Contains(logs.String(), sensitive) {
			t.Error("scoped provider logs exposed message details")
		}
	}
}
