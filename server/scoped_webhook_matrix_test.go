package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedWebhookListenerMatrix(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen, oldDefault, oldMax := config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment, config.MaxMessages = oldLocal, oldOpen, oldDefault, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-matrix.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = "", "/", true, false, ""
	setup()
	defer storage.Close()

	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Webhook matrix")
	if err != nil {
		t.Fatal(err)
	}
	var environments, writers, viewers []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("missing synthetic environment")
		}
		_, writer, err := storage.IssueServiceToken(ctx, items[0].ID, "writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		_, viewer, err := storage.IssueServiceToken(ctx, items[0].ID, "viewer", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		environments, writers, viewers = append(environments, items[0].ID), append(writers, writer), append(viewers, viewer)
	}

	manager, err := websession.NewLocal("http://127.0.0.1:8025", "/",
		func(context.Context, string, string) (websession.Principal, error) {
			return websession.Principal{}, errors.New("local login is not used")
		},
		func(context.Context, websession.Principal) bool { return false },
	)
	if err != nil {
		t.Fatal(err)
	}
	manager.SetTokenValidator(func(ctx context.Context, value string) (websession.ServicePrincipal, error) {
		token, err := storage.AuthenticateServiceToken(ctx, value)
		return websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}, err
	})
	api := httptest.NewServer(manager.Wrap(apiRoutes()))
	defer api.Close()
	listener := httptest.NewServer(http.HandlerFunc(webhookd.CaptureHandler))
	defer listener.Close()
	client := &http.Client{Timeout: 5 * time.Second}

	request := func(method, target, token, contentType string, body []byte, extra http.Header) (int, http.Header, []byte) {
		t.Helper()
		r, err := http.NewRequest(method, target, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		for name, values := range extra {
			r.Header[name] = values
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, response.Header, data
	}

	// A viewer cannot capture, even if it names another environment.
	for _, secret := range []string{"", "invalid", viewers[0]} {
		status, _, _ := request(http.MethodPost, listener.URL+"/rejected", secret, "text/plain", []byte("rejected-marker"), http.Header{"X-Devlab-Environment": {environments[1]}})
		if status != http.StatusUnauthorized {
			t.Fatalf("unauthorized capture returned %d", status)
		}
	}

	cases := []struct {
		name, method, contentType, bodyMarker string
		body                                  []byte
	}{
		{"json", "POST", "application/json; charset=utf-8", "body-json", []byte(`{"value":"body-json"}`)},
		{"xml", "PUT", "application/xml", "body-xml", []byte(`<value>body-xml</value>`)},
		{"form", "PATCH", "application/x-www-form-urlencoded", "body-form", []byte(`value=body-form`)},
		{"html", "DELETE", "text/html; charset=utf-8", "body-html", []byte(`<script>body-html</script>`)},
		{"binary", "OPTIONS", "application/octet-stream", "body-binary", append([]byte{0xff, 0}, []byte("body-binary")...)},
		{"empty", "GET", "text/plain", "", nil},
		{"head", "HEAD", "text/plain", "", nil},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			own, other := index%2, 1-index%2
			path, trace := "/matrix-path-"+tc.name, "matrix-trace-"+tc.name
			headers := http.Header{
				"X-Trace":             {trace},
				"X-Untrusted":         {`<img src=x onerror=alert(1)>`},
				"Cookie":              {"synthetic-cookie-secret"},
				"Proxy-Authorization": {"synthetic-proxy-secret"},
			}
			status, _, _ := request(tc.method, listener.URL+path+"?case="+tc.name, writers[own], tc.contentType, tc.body, headers)
			if status != http.StatusOK {
				t.Fatalf("capture returned %d", status)
			}
			base := api.URL + "/api/v1/environments/" + environments[own] + "/webhooks"
			otherBase := api.URL + "/api/v1/environments/" + environments[other] + "/webhooks"
			terms := []string{tc.method, path, trace}
			if tc.bodyMarker != "" {
				terms = append(terms, tc.bodyMarker)
			}
			id := ""
			for _, term := range terms {
				// The project inbox uses the cursor form of scoped search.
				query := "?query=" + url.QueryEscape(term) + "&cursor="
				status, _, data := request("GET", base+query, viewers[own], "", nil, nil)
				var result struct {
					Messages []struct{ ID string } `json:"messages"`
					Total    *int                  `json:"total"`
				}
				if status != http.StatusOK || json.Unmarshal(data, &result) != nil || result.Total == nil || *result.Total != 1 || len(result.Messages) != 1 {
					t.Fatalf("owned search for %q returned %d or the wrong count", term, status)
				}
				if id != "" && id != result.Messages[0].ID {
					t.Fatal("search terms returned different records")
				}
				id = result.Messages[0].ID
				status, _, data = request("GET", otherBase+query, viewers[other], "", nil, nil)
				if status != http.StatusOK || json.Unmarshal(data, &result) != nil || result.Total == nil || *result.Total != 0 || len(result.Messages) != 0 {
					t.Fatalf("other environment matched %q", term)
				}
			}
			status, detailHeaders, data := request("GET", base+"/"+id, viewers[own], "", nil, nil)
			var captured storage.WebhookRequest
			if status != http.StatusOK || json.Unmarshal(data, &captured) != nil || captured.Method != tc.method || captured.Path != path || captured.Query != "case="+tc.name || captured.ContentType != strings.Split(tc.contentType, ";")[0] || http.Header(captured.Headers).Get("X-Trace") != trace {
				t.Fatal("scoped detail changed the captured request")
			}
			if !strings.HasPrefix(detailHeaders.Get("Content-Type"), "application/json") || bytes.Contains(data, []byte("<script>")) || bytes.Contains(data, []byte("<img")) || http.Header(captured.Headers).Get("X-Untrusted") != `<img src=x onerror=alert(1)>` {
				t.Fatal("untrusted detail was not returned as escaped JSON")
			}
			for _, name := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
				if http.Header(captured.Headers).Get(name) != "" {
					t.Fatal("credential header was exposed")
				}
			}
			status, downloadHeaders, data := request("GET", base+"/"+id+"/body", viewers[own], "", nil, nil)
			if status != http.StatusOK || !bytes.Equal(data, tc.body) || downloadHeaders.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(downloadHeaders.Get("Content-Disposition"), "attachment") {
				t.Fatal("body download was not safe or byte-exact")
			}
			for _, target := range []string{base + "/" + id, base + "/" + id + "/body"} {
				status, _, data = request("GET", target, viewers[other], "", nil, nil)
				if status != http.StatusNotFound || bytes.Contains(data, []byte(trace)) || bytes.Contains(data, []byte(tc.bodyMarker)) && tc.bodyMarker != "" {
					t.Fatal("other environment obtained a record")
				}
			}
			status, _, _ = request("GET", otherBase+"/"+id, viewers[other], "", nil, nil)
			if status != http.StatusNotFound {
				t.Fatal("record was found under another environment")
			}
		})
	}
	for index, env := range environments {
		for _, term := range []string{"rejected-marker", "synthetic-cookie-secret", "synthetic-proxy-secret"} {
			target := api.URL + "/api/v1/environments/" + env + "/webhooks?query=" + url.QueryEscape(term) + "&cursor="
			status, _, data := request("GET", target, viewers[index], "", nil, nil)
			var result struct {
				Total    *int                  `json:"total"`
				Messages []struct{ ID string } `json:"messages"`
			}
			if status != http.StatusOK || json.Unmarshal(data, &result) != nil || result.Total == nil || *result.Total != 0 || len(result.Messages) != 0 {
				t.Fatalf("rejected or restricted data was searchable in environment %d", index)
			}
		}
	}
}
