package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestLocalManagementAPIsEnforceProjectAndGroupBoundaries(t *testing.T) {
	oldLocal, oldURL, oldAdmin, oldPassword := config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword
	oldDB, oldTenant, oldWebroot, oldManager := config.Database, config.TenantID, config.Webroot, sessionManager
	t.Cleanup(func() {
		config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword = oldLocal, oldURL, oldAdmin, oldPassword
		config.Database, config.TenantID, config.Webroot, sessionManager = oldDB, oldTenant, oldWebroot, oldManager
	})
	config.LocalAuth, config.LocalAdminUsername, config.LocalAdminPassword = true, "admin", "admin-test-password"
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "management.db"), "", "/"
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	app := httptest.NewUnstartedServer(nil)
	defer app.Close()
	config.LocalPublicURL = "http://" + app.Listener.Addr().String()
	ctx := context.Background()
	if err := InitSharedAuth(ctx); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob", "manager", "member", "stranger"} {
		if err := storage.CreateLocalUser(ctx, user, "member-test-password"); err != nil {
			t.Fatal(err)
		}
	}
	group, err := storage.CreateGroup(ctx, "Management test group")
	if err != nil {
		t.Fatal(err)
	}
	otherGroup, err := storage.CreateGroup(ctx, "Other test group")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob", "manager", "member"} {
		if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, user); err != nil {
			t.Fatal(err)
		}
	}
	projectA, err := storage.CreateProject(ctx, group.ID, "Project A")
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := storage.CreateProject(ctx, group.ID, "Project B")
	if err != nil {
		t.Fatal(err)
	}
	for _, grant := range []struct {
		project, username string
		role              access.Role
	}{
		{projectA.ID, "alice", access.Viewer},
		{projectB.ID, "bob", access.Developer},
		{projectA.ID, "manager", access.Admin},
	} {
		if err := storage.GrantProjectRole(ctx, grant.project, websession.LocalIssuer, grant.username, grant.role); err != nil {
			t.Fatal(err)
		}
	}
	envsA, err := storage.ListProjectEnvironments(ctx, projectA.ID)
	if err != nil || len(envsA) != 1 {
		t.Fatal("project A fixture has no default environment")
	}
	envsB, err := storage.ListProjectEnvironments(ctx, projectB.ID)
	if err != nil || len(envsB) != 1 {
		t.Fatal("project B fixture has no default environment")
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()

	newClient := func() *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	call := func(client *http.Client, method, path, body string) (int, []byte) {
		t.Helper()
		r, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", app.URL)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, data
	}
	login := func(username, password string) *http.Client {
		t.Helper()
		client := newClient()
		form := url.Values{"username": {username}, "password": {password}}
		r, err := http.NewRequest(http.MethodPost, app.URL+"/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", app.URL)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusSeeOther {
			t.Fatalf("synthetic user %s could not sign in: %d", username, response.StatusCode)
		}
		return client
	}
	admin := login("admin", "admin-test-password")
	alice := login("alice", "member-test-password")
	bob := login("bob", "member-test-password")
	manager := login("manager", "member-test-password")
	member := login("member", "member-test-password")
	check := func(client *http.Client, method, path, body string, want int) []byte {
		t.Helper()
		status, data := call(client, method, path, body)
		if status != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, status, want)
		}
		return data
	}
	groupPath := "/api/v1/groups/" + group.ID
	otherGroupPath := "/api/v1/groups/" + otherGroup.ID
	projectAPath := "/api/v1/projects/" + projectA.ID
	projectBPath := "/api/v1/projects/" + projectB.ID
	envAPath := "/api/v1/environments/" + envsA[0].ID
	envBPath := "/api/v1/environments/" + envsB[0].ID

	check(newClient(), http.MethodGet, "/api/v1/groups", "", http.StatusUnauthorized)
	visibleGroups := check(alice, http.MethodGet, "/api/v1/groups", "", http.StatusOK)
	var groupListing struct {
		Groups []storage.Group `json:"groups"`
	}
	if err := json.Unmarshal(visibleGroups, &groupListing); err != nil || len(groupListing.Groups) != 1 || groupListing.Groups[0].ID != group.ID {
		t.Fatal("group listing exposed a group without membership")
	}
	check(alice, http.MethodGet, groupPath+"/members", "", http.StatusOK)
	check(alice, http.MethodGet, otherGroupPath+"/members", "", http.StatusNotFound)
	check(alice, http.MethodGet, otherGroupPath+"/projects", "", http.StatusNotFound)
	check(alice, http.MethodPost, "/api/v1/groups", `{"name":"Denied"}`, http.StatusForbidden)
	check(manager, http.MethodDelete, otherGroupPath, "", http.StatusForbidden)
	check(manager, http.MethodPost, groupPath+"/members", `{"subject":"stranger"}`, http.StatusForbidden)
	check(manager, http.MethodDelete, groupPath+"/members", `{"subject":"alice"}`, http.StatusForbidden)
	check(manager, http.MethodPost, groupPath+"/projects", `{"name":"Denied"}`, http.StatusForbidden)
	check(alice, http.MethodGet, "/api/v1/groups/missing/members", "", http.StatusNotFound)

	for _, tc := range []struct {
		client *http.Client
		id     string
	}{
		{alice, projectA.ID}, {bob, projectB.ID}, {manager, projectA.ID},
	} {
		body := check(tc.client, http.MethodGet, groupPath+"/projects", "", http.StatusOK)
		var listing struct {
			Projects []storage.Project `json:"projects"`
		}
		if err := json.Unmarshal(body, &listing); err != nil || len(listing.Projects) != 1 || listing.Projects[0].ID != tc.id {
			t.Fatal("project listing was not restricted to the caller's explicit grant")
		}
	}
	body := check(member, http.MethodGet, groupPath+"/projects", "", http.StatusOK)
	var empty struct {
		Projects []storage.Project `json:"projects"`
	}
	if err := json.Unmarshal(body, &empty); err != nil || len(empty.Projects) != 0 {
		t.Fatal("group membership alone exposed a project")
	}
	for _, suffix := range []string{"", "/environments", "/members"} {
		check(alice, http.MethodGet, projectAPath+suffix, "", http.StatusOK)
		check(alice, http.MethodGet, projectBPath+suffix, "", http.StatusNotFound)
		check(bob, http.MethodGet, projectAPath+suffix, "", http.StatusNotFound)
		check(bob, http.MethodGet, projectBPath+suffix, "", http.StatusOK)
		check(member, http.MethodGet, projectAPath+suffix, "", http.StatusNotFound)
		check(alice, http.MethodGet, "/api/v1/projects/missing"+suffix, "", http.StatusNotFound)
		check(admin, http.MethodGet, projectBPath+suffix, "", http.StatusOK)
	}
	check(manager, http.MethodPost, "/api/v1/projects/missing/environments", `{"name":"Denied"}`, http.StatusNotFound)
	check(manager, http.MethodPost, "/api/v1/projects/missing/members", `{"subject":"member","role":"viewer"}`, http.StatusNotFound)
	check(alice, http.MethodPost, projectAPath+"/environments", `{"name":"Denied"}`, http.StatusNotFound)
	check(bob, http.MethodPost, projectBPath+"/environments", `{"name":"Denied"}`, http.StatusNotFound)
	check(manager, http.MethodPost, projectBPath+"/environments", `{"name":"Denied"}`, http.StatusNotFound)
	check(manager, http.MethodPost, projectAPath+"/environments", `{"name":"Staging"}`, http.StatusCreated)
	check(alice, http.MethodPost, projectAPath+"/members", `{"subject":"member","role":"viewer"}`, http.StatusNotFound)
	check(bob, http.MethodPost, projectBPath+"/members", `{"subject":"member","role":"viewer"}`, http.StatusNotFound)
	check(manager, http.MethodPost, projectBPath+"/members", `{"subject":"member","role":"viewer"}`, http.StatusNotFound)
	check(bob, http.MethodDelete, projectBPath+"/members", `{"subject":"bob"}`, http.StatusNotFound)
	check(manager, http.MethodDelete, projectBPath+"/members", `{"subject":"bob"}`, http.StatusNotFound)
	check(manager, http.MethodPost, projectAPath+"/members", `{"subject":"stranger","role":"viewer"}`, http.StatusBadRequest)
	check(manager, http.MethodPost, projectAPath+"/members", `{"subject":"member","role":"viewer"}`, http.StatusNoContent)
	check(member, http.MethodGet, projectAPath, "", http.StatusOK)
	check(alice, http.MethodDelete, projectAPath+"/members", `{"subject":"member"}`, http.StatusNotFound)
	check(manager, http.MethodDelete, projectAPath+"/members", `{"subject":"member"}`, http.StatusNoContent)
	check(member, http.MethodGet, projectAPath, "", http.StatusNotFound)

	check(alice, http.MethodGet, envAPath+"/retention", "", http.StatusOK)
	check(alice, http.MethodGet, envBPath+"/retention", "", http.StatusNotFound)
	check(bob, http.MethodGet, envBPath+"/retention", "", http.StatusOK)
	check(member, http.MethodGet, envAPath+"/retention", "", http.StatusNotFound)
	check(admin, http.MethodGet, envBPath+"/retention", "", http.StatusOK)
	check(alice, http.MethodPut, envAPath+"/retention", `{"max_age_seconds":0}`, http.StatusNotFound)
	check(bob, http.MethodPut, envBPath+"/retention", `{"max_age_seconds":0}`, http.StatusNotFound)
	check(manager, http.MethodPut, envBPath+"/retention", `{"max_age_seconds":0}`, http.StatusNotFound)
	check(manager, http.MethodPut, envAPath+"/retention", `{"max_age_seconds":0}`, http.StatusNoContent)
	check(alice, http.MethodGet, envAPath+"/tokens", "", http.StatusNotFound)
	check(manager, http.MethodGet, envBPath+"/tokens", "", http.StatusNotFound)
	check(manager, http.MethodPost, envBPath+"/tokens", `{"name":"Denied","role":"viewer","ttl_seconds":60}`, http.StatusNotFound)
	check(manager, http.MethodGet, envAPath+"/tokens", "", http.StatusOK)
	check(manager, http.MethodGet, "/api/v1/environments/missing/retention", "", http.StatusNotFound)
	check(manager, http.MethodPut, "/api/v1/environments/missing/retention", `{"max_age_seconds":0}`, http.StatusNotFound)
	check(manager, http.MethodGet, "/api/v1/environments/missing/tokens", "", http.StatusNotFound)
	tokenBody := check(manager, http.MethodPost, envAPath+"/tokens", `{"name":"test","role":"viewer","ttl_seconds":60}`, http.StatusCreated)
	var issued struct {
		Token  storage.ServiceToken `json:"token"`
		Secret string               `json:"secret"`
	}
	if err := json.Unmarshal(tokenBody, &issued); err != nil || issued.Token.ID == "" || issued.Secret == "" {
		t.Fatal("authorized token creation returned no credential")
	}
	developerBody := check(manager, http.MethodPost, envAPath+"/tokens", `{"name":"developer","role":"developer","ttl_seconds":60}`, http.StatusCreated)
	var developer struct {
		Token  storage.ServiceToken `json:"token"`
		Secret string               `json:"secret"`
	}
	if err := json.Unmarshal(developerBody, &developer); err != nil || developer.Token.ID == "" || developer.Secret == "" {
		t.Fatal("authorized developer token creation returned no credential")
	}
	serviceCheck := func(secret, method, path, body string, want int) {
		t.Helper()
		r, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+secret)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		response, err := newClient().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("service %s %s returned %d, want %d", method, path, response.StatusCode, want)
		}
	}
	for _, secret := range []string{issued.Secret, developer.Secret} {
		serviceCheck(secret, http.MethodGet, projectAPath, "", http.StatusUnauthorized)
		serviceCheck(secret, http.MethodGet, envAPath+"/retention", "", http.StatusOK)
		serviceCheck(secret, http.MethodGet, envBPath+"/retention", "", http.StatusNotFound)
		serviceCheck(secret, http.MethodPut, envAPath+"/retention", `{"max_age_seconds":0}`, http.StatusNotFound)
		serviceCheck(secret, http.MethodGet, envAPath+"/tokens", "", http.StatusNotFound)
		serviceCheck(secret, http.MethodPost, envAPath+"/tokens", `{"name":"Denied","role":"viewer","ttl_seconds":60}`, http.StatusNotFound)
		serviceCheck(secret, http.MethodDelete, envAPath+"/tokens/"+issued.Token.ID, "", http.StatusNotFound)
	}
	check(admin, http.MethodDelete, envBPath+"/tokens/"+issued.Token.ID, "", http.StatusNotFound)
	check(manager, http.MethodDelete, envBPath+"/tokens/"+issued.Token.ID, "", http.StatusNotFound)
	check(alice, http.MethodDelete, envAPath+"/tokens/"+issued.Token.ID, "", http.StatusNotFound)
	check(manager, http.MethodDelete, envAPath+"/tokens/"+issued.Token.ID, "", http.StatusNoContent)
	check(manager, http.MethodDelete, envAPath+"/tokens/"+developer.Token.ID, "", http.StatusNoContent)

	created := check(admin, http.MethodPost, "/api/v1/groups", `{"name":"Temporary group"}`, http.StatusCreated)
	var temporary storage.Group
	if err := json.Unmarshal(created, &temporary); err != nil || temporary.ID == "" {
		t.Fatal("administrator group creation returned no group ID")
	}
	temporaryPath := "/api/v1/groups/" + temporary.ID
	check(admin, http.MethodPost, temporaryPath+"/members", `{"subject":"stranger"}`, http.StatusNoContent)
	check(admin, http.MethodDelete, temporaryPath+"/members", `{"subject":"stranger"}`, http.StatusNoContent)
	check(admin, http.MethodDelete, temporaryPath, "", http.StatusNoContent)
	check(admin, http.MethodPost, groupPath+"/projects", `{"name":"Administrator project"}`, http.StatusCreated)
}
