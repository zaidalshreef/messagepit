package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCorrelatedVerificationCodesAreScopedAndUnambiguous(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Code tests")
	if err != nil {
		t.Fatal(err)
	}
	issuer := "https://id.example"
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, issuer, subject); err != nil {
			t.Fatal(err)
		}
	}
	newEnvironment := func(name string) (storage.ProjectEnvironment, string) {
		t.Helper()
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatalf("creating environment: %v", err)
		}
		return environments[0], project.ID
	}
	env, projectID := newEnvironment("Project A")
	other, _ := newEnvironment("Project B")
	if err := storage.GrantProjectRole(ctx, projectID, issuer, "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}

	storeEmailWithSubject := func(environmentID, correlation, contentType, subject, body string) string {
		t.Helper()
		message := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: %s\r\nX-MessagePit-Correlation-ID: %s\r\nContent-Type: %s; charset=UTF-8\r\n\r\n%s\r\n", subject, correlation, contentType, body))
		id, err := storage.StoreInEnvironment(ctx, environmentID, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	storeEmail := func(environmentID, correlation, contentType, body string) string {
		t.Helper()
		return storeEmailWithSubject(environmentID, correlation, contentType, "Code test", body)
	}
	storeSMS := func(environmentID, correlation, body string) string {
		t.Helper()
		id, err := storage.StoreSMSInEnvironment(ctx, environmentID, "+155501", "+155502", body, "test", correlation)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	emailID := storeEmail(env.ID, "test-run", "text/plain", "Your verification code is 005812.")
	smsID := storeSMS(env.ID, "test-run", "Your verification code is 654321.")
	storeEmail(env.ID, "test-run", "text/plain", "This message has no code.")
	storeEmail(other.ID, "test-run", "text/plain", "Your OTP is 999999.")
	storeSMS(other.ID, "test-run", "Your OTP is 999999.")
	storeSMS(env.ID, "other-run", "Your OTP is 999999.")
	storeEmail(env.ID, "html-run", "text/html", "<p>Your verification code is <strong>112233</strong></p>")

	router := apiRoutes()
	alice := websession.Principal{Issuer: issuer, Subject: "alice"}
	bob := websession.Principal{Issuer: issuer, Subject: "bob"}
	token, _, err := storage.IssueServiceToken(ctx, env.ID, "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	viewer := websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
	request := func(environmentID, correlation, kind string, principal *websession.Principal, service *websession.ServicePrincipal) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environmentID+"/correlations/"+correlation+"/otp?kind="+kind, nil)
		if principal != nil {
			r = r.WithContext(websession.WithPrincipal(r.Context(), *principal))
		}
		if service != nil {
			r = r.WithContext(websession.WithServicePrincipal(r.Context(), *service))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || (body != "" && w.Body.String() != body) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("code lookup: got %d, cache %q, body %q", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
		}
	}
	check(request(env.ID, "test-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"005812\"}\n")
	check(request(env.ID, "test-run", "sms", nil, &viewer), http.StatusOK, "{\"code\":\"654321\"}\n")
	check(request(env.ID, "html-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"112233\"}\n")
	check(request(env.ID, "test-run", "sms", &bob, nil), http.StatusNotFound, "")
	check(request(other.ID, "test-run", "sms", &alice, nil), http.StatusNotFound, "")
	check(request(other.ID, "test-run", "sms", nil, &viewer), http.StatusNotFound, "")
	check(request(env.ID, "missing-run", "sms", &alice, nil), http.StatusNotFound, "")
	check(request(env.ID, "test-run", "webhooks", &alice, nil), http.StatusBadRequest, "")
	check(request(env.ID, "test-run", "", &alice, nil), http.StatusBadRequest, "")
	check(request(env.ID, "bad%20id", "sms", &alice, nil), http.StatusBadRequest, "")
	storeSMS(env.ID, "arabic-run", "رمز التحقق: ٠١٢٣٤٥")
	storeSMS(env.ID, "arabic-run", "OTP: 012345")
	check(request(env.ID, "arabic-run", "sms", nil, &viewer), http.StatusOK, "{\"code\":\"012345\"}\n")
	storeSMS(env.ID, "arabic-run", "OTP: ۶۵۴۳۲۱")
	check(request(env.ID, "arabic-run", "sms", nil, &viewer), http.StatusConflict, "")
	falseArabic := storeSMS(env.ID, "arabic-label-run", "يرمز التحقق للطلب 123456")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env.ID+"/sms/"+falseArabic+"/otp", nil)
	r = r.WithContext(websession.WithServicePrincipal(r.Context(), viewer))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	check(w, http.StatusNotFound, "")
	check(request(env.ID, "arabic-label-run", "sms", nil, &viewer), http.StatusNotFound, "")
	storeSMS(env.ID, "arabic-label-run", "ورمز التحقق: ٦٥٤٣٢١")
	check(request(env.ID, "arabic-label-run", "sms", nil, &viewer), http.StatusOK, "{\"code\":\"654321\"}\n")
	storeEmailWithSubject(env.ID, "arabic-false-subject-run", "text/plain", "يرمز التحقق للطلب", "Please use the following code: 004201")
	check(request(env.ID, "arabic-false-subject-run", "messages", &alice, nil), http.StatusNotFound, "")
	storeSMS(env.ID, "unsupported-run", "OTP: 123456")
	storeSMS(env.ID, "unsupported-run", "OTP: १२३४५६")
	check(request(env.ID, "unsupported-run", "sms", nil, &viewer), http.StatusUnprocessableEntity, "")
	splitSMS := storeSMS(env.ID, "split-sms-run", "OTP: 1234-5678")
	storeSMS(env.ID, "split-sms-run", "OTP: 654321")
	splitEmail := storeEmailWithSubject(env.ID, "split-email-run", "text/plain", "Senaei One-time Password", "Please use the following code: ١٢٣٤\u200f٥٦٧٨")
	alphaSMS := storeSMS(env.ID, "alpha-sms-run", "OTP: ABC-1234")
	storeSMS(env.ID, "alpha-sms-run", "OTP: 654321")
	for _, record := range []struct{ kind, id string }{{"sms", splitSMS}, {"messages", splitEmail}, {"sms", alphaSMS}} {
		for _, tc := range []struct {
			environment string
			principal   websession.Principal
			status      int
		}{
			{env.ID, alice, http.StatusUnprocessableEntity},
			{env.ID, bob, http.StatusNotFound},
			{other.ID, alice, http.StatusNotFound},
		} {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+tc.environment+"/"+record.kind+"/"+record.id+"/otp", nil)
			r = r.WithContext(websession.WithPrincipal(r.Context(), tc.principal))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			body := ""
			if tc.status == http.StatusUnprocessableEntity {
				body = "Unsupported verification code format\n"
			}
			check(w, tc.status, body)
		}
	}
	check(request(env.ID, "split-sms-run", "sms", nil, &viewer), http.StatusUnprocessableEntity, "Unsupported verification code format\n")
	check(request(env.ID, "split-sms-run", "sms", &bob, nil), http.StatusNotFound, "")
	check(request(env.ID, "split-email-run", "messages", &alice, nil), http.StatusUnprocessableEntity, "Unsupported verification code format\n")
	check(request(env.ID, "alpha-sms-run", "sms", nil, &viewer), http.StatusUnprocessableEntity, "Unsupported verification code format\n")
	storeEmail(env.ID, "arabic-email-run", "text/html", "<p>رمز التحقق: <strong>٠٠٥٨١٢</strong></p>")
	check(request(env.ID, "arabic-email-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"005812\"}\n")
	senaeiText := "Senaei One-time Password\n\nPlease use the following code to complete your request: 004201\n\nThanks,\nSenaei"
	senaeiID := storeEmailWithSubject(env.ID, "senaei-email-run", "text/plain", "Senaei One-time Password", senaeiText)
	check(request(env.ID, "senaei-email-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"004201\"}\n")
	check(request(env.ID, "senaei-email-run", "messages", &bob, nil), http.StatusNotFound, "")
	direct := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env.ID+"/messages/"+senaeiID+"/otp", nil)
	direct = direct.WithContext(websession.WithPrincipal(direct.Context(), alice))
	directResult := httptest.NewRecorder()
	router.ServeHTTP(directResult, direct)
	if directResult.Code != http.StatusOK || directResult.Body.String() != "{\"code\":\"004201\"}\n" {
		t.Fatalf("Senaei email code lookup returned %d", directResult.Code)
	}
	storeEmailWithSubject(env.ID, "senaei-html-run", "text/html", "Senaei One-time Password", "<p>Please use the following code to complete your request: <strong>004201</strong></p>")
	check(request(env.ID, "senaei-html-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"004201\"}\n")
	storeEmailWithSubject(env.ID, "generic-code-run", "text/plain", "Order update", "Please use the following code to complete your request: 004201")
	check(request(env.ID, "generic-code-run", "messages", &alice, nil), http.StatusNotFound, "")
	storeEmailWithSubject(env.ID, "false-context-run", "text/plain", "Hotpot order", "Please use the following code to complete your request: 004201")
	check(request(env.ID, "false-context-run", "messages", &alice, nil), http.StatusNotFound, "")
	storeEmailWithSubject(env.ID, "offer-run", "text/plain", "One-time offer", "Please use the following code to complete your request: 004201")
	check(request(env.ID, "offer-run", "messages", &alice, nil), http.StatusNotFound, "")
	storeEmailWithSubject(env.ID, "senaei-conflict-run", "text/plain", "Senaei One-time Password", "Please use the following code to complete your request: 004201. OTP: 987654")
	check(request(env.ID, "senaei-conflict-run", "messages", &alice, nil), http.StatusConflict, "")
	storeSMS(env.ID, "unrelated-word-run", "Hotpot order 123456")
	check(request(env.ID, "unrelated-word-run", "sms", &alice, nil), http.StatusNotFound, "")
	storeSMS(env.ID, "unrelated-word-run", "OTP: 654321")
	check(request(env.ID, "unrelated-word-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"654321\"}\n")

	// Exercise the documented CI flow through the service-token boundary.
	t.Run("CI viewer credentials", func(t *testing.T) {
		for _, tool := range []string{"bash", "curl", "jq"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skipf("%s is required to test the CI workflow", tool)
			}
		}
		manager, err := websession.NewLocal("http://127.0.0.1:8025", "/",
			func(context.Context, string, string) (websession.Principal, error) {
				return websession.Principal{}, errors.New("local login is not used by this test")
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
		app := httptest.NewServer(manager.Wrap(router))
		defer app.Close()
		issued, secret, err := storage.IssueServiceToken(ctx, env.ID, "CI viewer", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command("bash", "-c", `
set -euo pipefail
set +x
MESSAGEPIT_EXPECT_EMAILS=0 MESSAGEPIT_EXPECT_SMS=1 \
  MESSAGEPIT_EXPECT_SMS_BODY='verification code' bash ../scripts/assert-captures.sh
api="${MESSAGEPIT_URL%/}/api/v1/environments/$MESSAGEPIT_ENVIRONMENT_ID"
code=$(printf 'header = "Authorization: Bearer %s"\n' "$MESSAGEPIT_TOKEN" |
  curl -q --config - --noproxy '*' --proto '=http,https' --fail --silent --show-error \
    --max-time 10 --url "$api/correlations/$MESSAGEPIT_CORRELATION_ID/otp?kind=sms" |
  jq -er '.code')
test "$code" = 654321
`)
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "MESSAGEPIT_") {
				command.Env = append(command.Env, value)
			}
		}
		command.Env = append(command.Env,
			"MESSAGEPIT_URL="+app.URL, "MESSAGEPIT_ENVIRONMENT_ID="+env.ID, "MESSAGEPIT_CORRELATION_ID=test-run",
			"MESSAGEPIT_TOKEN="+secret, "MESSAGEPIT_WAIT_SECONDS=0")
		output, err := command.CombinedOutput()
		if err != nil || strings.Contains(string(output), secret) || strings.Contains(string(output), "654321") {
			t.Fatal("CI capture assertion failed or exposed a credential or code")
		}
		requestWithToken := func() (int, string) {
			t.Helper()
			r, err := http.NewRequest(http.MethodGet, app.URL+"/api/v1/environments/"+env.ID+"/correlations/test-run/otp?kind=sms", nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Authorization", "Bearer "+secret)
			response, err := (&http.Client{Timeout: 5 * time.Second}).Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			return response.StatusCode, string(body)
		}
		if status, body := requestWithToken(); status != http.StatusOK || body != "{\"code\":\"654321\"}\n" {
			t.Fatal("CI viewer could not retrieve its correlated code")
		}
		if err := storage.RevokeServiceToken(ctx, env.ID, issued.ID); err != nil {
			t.Fatal(err)
		}
		if status, _ := requestWithToken(); status != http.StatusUnauthorized {
			t.Fatal("revoked viewer credential could still retrieve a code")
		}
	})

	storeEmail(env.ID, "test-run", "text/plain", "OTP: 005812")
	check(request(env.ID, "test-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"005812\"}\n")
	storeEmail(env.ID, "test-run", "text/plain", "OTP: 777777")
	ambiguous := request(env.ID, "test-run", "messages", &alice, nil)
	check(ambiguous, http.StatusConflict, "")
	if strings.Contains(ambiguous.Body.String(), "005812") || strings.Contains(ambiguous.Body.String(), "777777") {
		t.Fatal("ambiguous response revealed a verification code")
	}
	storeSMS(env.ID, "ambiguous-run", "OTP: 123456 and verification code: 987654")
	check(request(env.ID, "ambiguous-run", "sms", &alice, nil), http.StatusConflict, "")
	check(request(env.ID, "test-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"654321\"}\n")

	emails, err := storage.ListEnvironmentMessages(env.ID, 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range emails {
		if email.ID == emailID && email.Read {
			t.Fatal("correlated lookup marked an email as read")
		}
	}
	sms, err := storage.GetSMS(smsID)
	if err != nil || sms.Read {
		t.Fatal("correlated lookup changed the SMS read status")
	}

	storeSMS(env.ID, "mixed-channel-run", "OTP: 112233")
	for range 110 {
		if _, err := storage.StoreWebhookInEnvironment(ctx, env.ID, "POST", "/", "", map[string][]string{storage.CorrelationHeader: {"mixed-channel-run"}}, []byte("synthetic"), "text/plain", ""); err != nil {
			t.Fatal(err)
		}
	}
	check(request(env.ID, "mixed-channel-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"112233\"}\n")
	storeEmail(env.ID, "mixed-email-run", "text/plain", "OTP: 445566")
	for range 110 {
		storeSMS(env.ID, "mixed-email-run", "no code")
	}
	check(request(env.ID, "mixed-email-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"445566\"}\n")

	for range 99 {
		storeSMS(env.ID, "limit-run", "OTP: 123456")
	}
	check(request(env.ID, "limit-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"123456\"}\n")
	storeSMS(env.ID, "limit-run", "no code")
	check(request(env.ID, "limit-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"123456\"}\n")
	storeSMS(env.ID, "limit-run", "no code")
	check(request(env.ID, "limit-run", "sms", &alice, nil), http.StatusOK, "{\"code\":\"123456\"}\n")

	storeSMS(env.ID, "oldest-conflict-run", "OTP: 777777")
	time.Sleep(20 * time.Millisecond)
	for range 99 {
		storeSMS(env.ID, "oldest-conflict-run", "OTP: 123456")
	}
	oldestConflict := request(env.ID, "oldest-conflict-run", "sms", &alice, nil)
	check(oldestConflict, http.StatusConflict, "")
	if strings.Contains(oldestConflict.Body.String(), "777777") || strings.Contains(oldestConflict.Body.String(), "123456") {
		t.Fatal("ambiguous response revealed a verification code")
	}

	// The only code is older than more than a thousand same-channel captures.
	storeSMS(env.ID, "large-sms-run", "OTP: 314159")
	storeSMS(other.ID, "large-sms-run", "OTP: 777777")
	time.Sleep(20 * time.Millisecond)
	for range 1005 {
		storeSMS(env.ID, "large-sms-run", "No code here")
	}
	check(request(env.ID, "large-sms-run", "sms", nil, &viewer), http.StatusOK, "{\"code\":\"314159\"}\n")
	check(request(other.ID, "large-sms-run", "sms", nil, &viewer), http.StatusNotFound, "")

	// A conflicting code on an older page must never be overlooked.
	storeSMS(env.ID, "large-conflict-run", "OTP: 777777")
	time.Sleep(20 * time.Millisecond)
	for range 120 {
		storeSMS(env.ID, "large-conflict-run", "OTP: 123456")
	}
	largeConflict := request(env.ID, "large-conflict-run", "sms", &alice, nil)
	check(largeConflict, http.StatusConflict, "")
	if strings.Contains(largeConflict.Body.String(), "777777") || strings.Contains(largeConflict.Body.String(), "123456") {
		t.Fatal("ambiguous paged response revealed a verification code")
	}

	storeEmail(env.ID, "large-email-run", "text/plain", "OTP: 246810")
	time.Sleep(20 * time.Millisecond)
	for range 120 {
		storeEmail(env.ID, "large-email-run", "text/plain", "No code here")
	}
	check(request(env.ID, "large-email-run", "messages", &alice, nil), http.StatusOK, "{\"code\":\"246810\"}\n")
}
