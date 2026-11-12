package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCorrelationObservationAPIRequiresSameAuthorizedOwnerAndScope(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Observation API")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"A", "B"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatalf("environments: %v", err)
		}
		envs = append(envs, environments[0].ID)
	}
	const flow, privateBody = "api-observation", "private synthetic 923456"
	id, err := storage.StoreSMSInEnvironment(ctx, envs[0], "a", "b", privateBody, "", flow)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/environments/" + envs[0] + "/correlations/" + flow + "/observations"
	serviceA := websession.ServicePrincipal{ID: "service-a", EnvironmentID: envs[0], Role: access.Viewer}
	serviceB := websession.ServicePrincipal{ID: "service-b", EnvironmentID: envs[0], Role: access.Viewer}
	otherEnv := websession.ServicePrincipal{ID: "service-c", EnvironmentID: envs[1], Role: access.Viewer}
	noRead := websession.ServicePrincipal{ID: "service-d", EnvironmentID: envs[0], Role: access.Role("unknown")}
	router := apiRoutes()
	request := func(method, path string, principal *websession.ServicePrincipal) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if principal != nil {
			r = r.WithContext(websession.WithServicePrincipal(r.Context(), *principal))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("observation response can be cached")
		}
		if strings.Contains(w.Body.String(), privateBody) || strings.Contains(w.Body.String(), "923456") {
			t.Fatal("observation exposed message content")
		}
		return w
	}
	if w := request(http.MethodPost, path, nil); w.Code != http.StatusNotFound {
		t.Fatalf("anonymous create: %d", w.Code)
	}
	w := request(http.MethodPost, path, &serviceA)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var observation storage.CorrelationObservation
	if err := json.Unmarshal(w.Body.Bytes(), &observation); err != nil || observation.ID == "" || !observation.SMS || observation.Email || observation.Webhooks {
		t.Fatalf("initial observation: %+v %v", observation, err)
	}
	if err := storage.DeleteEnvironmentRecord(ctx, "sms", id, envs[0]); err != nil {
		t.Fatal(err)
	}
	item := path + "/" + observation.ID
	if w := request(http.MethodGet, item, &serviceA); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"sms":true`) {
		t.Fatalf("read after delete: %d %s", w.Code, w.Body)
	}
	for _, principal := range []*websession.ServicePrincipal{nil, &serviceB, &otherEnv, &noRead} {
		if w := request(http.MethodGet, item, principal); w.Code != http.StatusNotFound {
			t.Fatalf("other identity read observation: %d", w.Code)
		}
		if w := request(http.MethodDelete, item, principal); w.Code != http.StatusNotFound {
			t.Fatalf("other identity deleted observation: %d", w.Code)
		}
	}
	if w := request(http.MethodGet, strings.Replace(item, flow, "other-flow", 1), &serviceA); w.Code != http.StatusNotFound {
		t.Fatalf("other flow read observation: %d", w.Code)
	}
	if w := request(http.MethodDelete, item, &serviceA); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := request(http.MethodGet, item, &serviceA); w.Code != http.StatusNotFound {
		t.Fatalf("deleted observation readable: %d", w.Code)
	}
	localRequest := func(method, path, subject string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.LocalIssuer, Subject: subject, Admin: true}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	localCreated := localRequest(http.MethodPost, path, "local-a")
	if localCreated.Code != http.StatusCreated {
		t.Fatalf("local user create: %d", localCreated.Code)
	}
	if err := json.Unmarshal(localCreated.Body.Bytes(), &observation); err != nil {
		t.Fatal(err)
	}
	localItem := path + "/" + observation.ID
	if got := localRequest(http.MethodGet, localItem, "local-a"); got.Code != http.StatusOK {
		t.Fatalf("local owner read: %d", got.Code)
	}
	if got := localRequest(http.MethodGet, localItem, "local-b"); got.Code != http.StatusNotFound {
		t.Fatalf("another local user read observation: %d", got.Code)
	}
	if got := request(http.MethodGet, localItem, &serviceA); got.Code != http.StatusNotFound {
		t.Fatalf("service read local user observation: %d", got.Code)
	}
	if got := localRequest(http.MethodDelete, localItem, "local-a"); got.Code != http.StatusNoContent {
		t.Fatalf("local owner delete: %d", got.Code)
	}
}
