package apiv1

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

type verificationFixture struct {
	project     storage.Project
	environment string
	principal   websession.Principal
	record      string
	channel     string
}

func newVerificationFixture(t *testing.T, channel, body string) verificationFixture {
	t.Helper()
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "verification.db"), "", "/"
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
	})
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "alice", "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "alice", "synthetic-test-password")
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Verification tests")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("default environment: %v", err)
	}
	f := verificationFixture{project: project, environment: environments[0].ID, principal: principal, channel: channel}
	f.record = f.store(t, channel, "test-run", body)
	return f
}

func (f verificationFixture) store(t *testing.T, channel, correlation, body string) string {
	t.Helper()
	ctx := context.Background()
	var id string
	var err error
	switch channel {
	case "sms":
		id, err = storage.StoreSMSInEnvironment(ctx, f.environment, "+155501", "+155502", body, "", correlation)
	case "messages":
		message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Verification code\r\nX-MessagePit-Correlation-ID: " + correlation + "\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body + "\r\n")
		id, err = storage.StoreInEnvironment(ctx, f.environment, &message, nil)
	default:
		t.Fatalf("unsupported test channel %q", channel)
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f verificationFixture) request(correlated bool, service *websession.ServicePrincipal) *http.Request {
	path := "/api/v1/environments/" + f.environment + "/" + f.channel + "/" + f.record + "/otp"
	if correlated {
		path = "/api/v1/environments/" + f.environment + "/correlations/test-run/otp?kind=" + f.channel
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": f.channel, "record": f.record, "correlation": "test-run"})
	if service != nil {
		return r.WithContext(websession.WithServicePrincipal(r.Context(), *service))
	}
	return r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
}

func TestVerificationCodeRechecksAccessAndCorrelatedRecords(t *testing.T) {
	for _, channel := range []string{"sms", "messages"} {
		for _, correlated := range []bool{false, true} {
			for _, scenario := range []string{"active user", "open workspace", "project role revoked", "account disabled", "password reset", "active token", "token revoked", "token expired", "record deleted", "new correlated capture", "unrelated channel capture", "ambiguous code and revoked role"} {
				if !correlated && (scenario == "new correlated capture" || scenario == "unrelated channel capture") {
					continue
				}
				name := fmt.Sprintf("%s/correlated=%t/%s", channel, correlated, scenario)
				t.Run(name, func(t *testing.T) {
					body := "OTP: 004201"
					if scenario == "ambiguous code and revoked role" {
						body += "; OTP: 987654"
					}
					f := newVerificationFixture(t, channel, body)
					ctx := context.Background()
					var service *websession.ServicePrincipal
					if scenario == "active token" || scenario == "token revoked" || scenario == "token expired" {
						token, _, err := storage.IssueServiceToken(ctx, f.environment, "Synthetic viewer", access.Viewer, time.Hour)
						if err != nil {
							t.Fatal(err)
						}
						service = &websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
					}
					changed := false
					readCode := func(kind, id string) (string, error) {
						code, err := verificationCodeForRecord(kind, id)
						if changed {
							return code, err
						}
						changed = true
						var changeErr error
						switch scenario {
						case "project role revoked", "ambiguous code and revoked role":
							changeErr = storage.RevokeProjectRole(ctx, f.project.ID, websession.LocalIssuer, "alice")
						case "account disabled":
							changeErr = storage.DisableLocalUser(ctx, "alice")
						case "password reset":
							changeErr = storage.ResetLocalPassword(ctx, "alice", "synthetic-replacement-password")
						case "token revoked":
							changeErr = storage.RevokeServiceToken(ctx, f.environment, service.ID)
						case "token expired":
							var db *sql.DB
							db, changeErr = sql.Open("sqlite", config.Database)
							if changeErr == nil {
								_, changeErr = db.ExecContext(ctx, `UPDATE service_tokens SET Expires = ? WHERE ID = ?`, time.Now().Add(-time.Minute).UnixMilli(), service.ID)
								_ = db.Close()
							}
						case "record deleted":
							changeErr = storage.DeleteEnvironmentRecord(ctx, kind, id, f.environment)
						case "new correlated capture":
							f.store(t, channel, "test-run", "OTP: 998877")
						case "unrelated channel capture":
							other := "sms"
							if channel == "sms" {
								other = "messages"
							}
							f.store(t, other, "test-run", "OTP: 998877")
						}
						if changeErr != nil {
							t.Fatalf("change while reading: %v", changeErr)
						}
						return code, err
					}
					w := httptest.NewRecorder()
					r := f.request(correlated, service)
					if scenario == "open workspace" {
						r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
					}
					if correlated {
						environmentCorrelationCode(w, r, func(_ context.Context, kind, id string) (string, error) { return readCode(kind, id) })
					} else {
						environmentVerificationCode(w, r, readCode)
					}
					if !changed {
						t.Fatal("lookup did not read the captured record")
					}
					want := http.StatusNotFound
					switch scenario {
					case "active user", "open workspace", "active token", "unrelated channel capture":
						want = http.StatusOK
					case "new correlated capture":
						want = http.StatusServiceUnavailable
					case "record deleted":
						if correlated {
							want = http.StatusServiceUnavailable
						}
					}
					if w.Code != want {
						t.Fatalf("got status %d, want %d", w.Code, want)
					}
					if want == http.StatusOK && w.Body.String() != "{\"code\":\"004201\"}\n" {
						t.Fatal("authorized lookup returned the wrong code")
					}
					if want != http.StatusOK && (strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "Multiple verification codes")) {
						t.Fatal("lookup disclosed a code or its ambiguity after access changed")
					}
					if w.Header().Get("Cache-Control") != "no-store" {
						t.Fatal("verification result is cacheable")
					}
					if scenario == "new correlated capture" {
						again := httptest.NewRecorder()
						EnvironmentCorrelationCode(again, f.request(true, service))
						if again.Code != http.StatusConflict {
							t.Fatalf("retry did not detect conflicting codes: %d", again.Code)
						}
					}
				})
			}
		}
	}
}

func TestCorrelatedCodeRechecksChangesOnLaterPages(t *testing.T) {
	for _, channel := range []string{"sms", "messages"} {
		for _, change := range []string{"added capture", "deleted capture", "revoked role"} {
			t.Run(channel+"/"+change, func(t *testing.T) {
				f := newVerificationFixture(t, channel, "OTP: 004201")
				for range 125 {
					f.store(t, channel, "test-run", "No verification code")
				}
				reads := 0
				readCode := func(ctx context.Context, kind, id string) (string, error) {
					code, err := verificationCodeForRecordContext(ctx, kind, id)
					reads++
					if reads == 105 {
						switch change {
						case "added capture":
							f.store(t, channel, "test-run", "OTP: 998877")
						case "deleted capture":
							if err := storage.DeleteEnvironmentRecord(context.Background(), kind, id, f.environment); err != nil {
								t.Fatal(err)
							}
						case "revoked role":
							if err := storage.RevokeProjectRole(context.Background(), f.project.ID, websession.LocalIssuer, "alice"); err != nil {
								t.Fatal(err)
							}
						}
					}
					return code, err
				}
				w := httptest.NewRecorder()
				environmentCorrelationCode(w, f.request(true, nil), readCode)
				want := http.StatusServiceUnavailable
				if change == "revoked role" {
					want = http.StatusNotFound
				}
				if reads < 105 || w.Code != want || strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "998877") {
					t.Fatalf("later-page change: reads=%d status=%d", reads, w.Code)
				}
				if change == "added capture" {
					retry := httptest.NewRecorder()
					EnvironmentCorrelationCode(retry, f.request(true, nil))
					if retry.Code != http.StatusConflict {
						t.Fatalf("retry did not detect the conflicting code: %d", retry.Code)
					}
				}
			})
		}
	}
}

func TestCorrelatedCodeStopsWhenRequestIsCanceled(t *testing.T) {
	f := newVerificationFixture(t, "sms", "OTP: 004201")
	ctx, cancel := context.WithCancel(f.request(true, nil).Context())
	defer cancel()
	request := f.request(true, nil).WithContext(ctx)
	reads := 0
	w := httptest.NewRecorder()
	environmentCorrelationCode(w, request, func(ctx context.Context, kind, id string) (string, error) {
		reads++
		cancel()
		return verificationCodeForRecordContext(ctx, kind, id)
	})
	if reads != 1 || w.Code == http.StatusOK || strings.Contains(w.Body.String(), "004201") {
		t.Fatalf("canceled lookup returned a result: reads=%d status=%d", reads, w.Code)
	}
	retry := httptest.NewRecorder()
	EnvironmentCorrelationCode(retry, f.request(true, nil))
	if retry.Code != http.StatusOK {
		t.Fatalf("lookup after cancellation returned %d", retry.Code)
	}
}

func TestCorrelatedCodeScanHonorsDeadline(t *testing.T) {
	f := newVerificationFixture(t, "sms", "OTP: 004201")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := scanCorrelatedCodeRecords(ctx, f.environment, "test-run", "sms", func(string) {
		<-ctx.Done()
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed-out scan returned %v", err)
	}
}

func TestCorrelatedCodeLimitsConcurrentScans(t *testing.T) {
	f := newVerificationFixture(t, "sms", "OTP: 004201")
	started := make(chan struct{}, 4)
	results := make(chan int, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var wg sync.WaitGroup
	defer func() { unblock(); wg.Wait() }()
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			environmentCorrelationCode(w, f.request(true, nil), func(ctx context.Context, kind, id string) (string, error) {
				started <- struct{}{}
				select {
				case <-release:
					return verificationCodeForRecordContext(ctx, kind, id)
				case <-ctx.Done():
					return "", ctx.Err()
				}
			})
			results <- w.Code
		}()
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent code lookup did not start")
		}
	}
	busy := httptest.NewRecorder()
	EnvironmentCorrelationCode(busy, f.request(true, nil))
	if busy.Code != http.StatusServiceUnavailable || strings.Contains(busy.Body.String(), "004201") {
		t.Fatalf("excess lookup returned %d", busy.Code)
	}
	unblock()
	for range 4 {
		select {
		case status := <-results:
			if status != http.StatusOK {
				t.Fatalf("active lookup returned %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("active lookup did not finish after release")
		}
	}
	retry := httptest.NewRecorder()
	EnvironmentCorrelationCode(retry, f.request(true, nil))
	if retry.Code != http.StatusOK {
		t.Fatalf("lookup after capacity was released returned %d", retry.Code)
	}
}

func TestVerificationCodeStopsAfterSessionLogout(t *testing.T) {
	for _, correlated := range []bool{false, true} {
		t.Run(fmt.Sprintf("correlated=%t", correlated), func(t *testing.T) {
			f := newVerificationFixture(t, "sms", "OTP: 004201")
			app := httptest.NewUnstartedServer(nil)
			origin := "http://" + app.Listener.Addr().String()
			manager, err := websession.NewLocal(origin, "/", storage.AuthenticateLocalUser, storage.LocalUserActive)
			if err != nil {
				t.Fatal(err)
			}
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			loggedOut := make(chan error, 1)
			readCode := func(kind, id string) (string, error) {
				code, readErr := verificationCodeForRecord(kind, id)
				logout, err := http.NewRequest(http.MethodPost, origin+"/auth/logout", nil)
				if err == nil {
					logout.Header.Set("Origin", origin)
					var response *http.Response
					response, err = client.Do(logout)
					if err == nil {
						response.Body.Close()
						if response.StatusCode != http.StatusNoContent {
							err = fmt.Errorf("logout returned %d", response.StatusCode)
						}
					}
				}
				loggedOut <- err
				return code, readErr
			}
			router := mux.NewRouter()
			if correlated {
				router.HandleFunc("/api/v1/environments/{env}/correlations/{correlation}/otp", func(w http.ResponseWriter, r *http.Request) {
					environmentCorrelationCode(w, r, func(_ context.Context, kind, id string) (string, error) { return readCode(kind, id) })
				})
			} else {
				router.HandleFunc("/api/v1/environments/{env}/{kind}/{record}/otp", func(w http.ResponseWriter, r *http.Request) {
					environmentVerificationCode(w, r, readCode)
				})
			}
			app.Config.Handler = manager.Wrap(router)
			app.Start()
			defer app.Close()
			form := url.Values{"username": {"alice"}, "password": {"synthetic-test-password"}}
			login, err := http.NewRequest(http.MethodPost, origin+"/auth/login", strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			login.Header.Set("Origin", origin)
			login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response, err := client.Do(login)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("login returned %d", response.StatusCode)
			}
			path := "/api/v1/environments/" + f.environment + "/sms/" + f.record + "/otp"
			if correlated {
				path = "/api/v1/environments/" + f.environment + "/correlations/test-run/otp?kind=sms"
			}
			response, err = client.Get(origin + path)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-loggedOut:
				if err != nil {
					t.Fatalf("logout during lookup: %v", err)
				}
			default:
				t.Fatal("lookup did not reach the record")
			}
			if response.StatusCode != http.StatusNotFound || strings.Contains(string(body), "004201") {
				t.Fatalf("lookup returned data after logout: status=%d", response.StatusCode)
			}
			if response.Header.Get("Cache-Control") != "no-store" {
				t.Fatal("verification result is cacheable")
			}
		})
	}
}
