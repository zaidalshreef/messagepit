package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSMSDomainOTPDirectAndCorrelated(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"footer only", "Your Example code is 004201.\n@example.test #004201", "004201", http.StatusOK},
		{"matching label", "OTP: 004201\n@example.test #٠٠٤٢٠١", "004201", http.StatusOK},
		{"conflict", "OTP: 004201\n@example.test #987654", "", http.StatusConflict},
		{"short label", "OTP: 123\n@example.test #004201", "", http.StatusUnprocessableEntity},
		{"unsupported digits", "OTP: 004201\n@example.test #००४२०१", "", http.StatusUnprocessableEntity},
		{"malformed footer", "OTP: 004201\n@example.test  #987654", "", http.StatusUnprocessableEntity},
		{"indented footer", "OTP: 004201\n\t@example.test #987654", "", http.StatusUnprocessableEntity},
		{"direction mark", "OTP: 004201\n\u200f@example.test #987654", "", http.StatusUnprocessableEntity},
		{"missing marker", "OTP: 004201\n@example.test 987654", "", http.StatusUnprocessableEntity},
		{"missing marker unicode space", "OTP: 004201\n@example.test\u00a0987654", "", http.StatusUnprocessableEntity},
		{"unicode line separator", "OTP: 004201\u2028@example.test #987654", "", http.StatusUnprocessableEntity},
		{"non-final footer", "OTP: 004201\n@example.test #987654\nsignature", "", http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerificationFixture(t, "sms", tc.body)
			check := func(correlated, open bool, status int, code string) {
				t.Helper()
				r := f.request(correlated, nil)
				if open {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
				}
				w := httptest.NewRecorder()
				if correlated {
					EnvironmentCorrelationCode(w, r)
				} else {
					EnvironmentVerificationCode(w, r)
				}
				if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("correlated=%t open=%t returned %d, want %d", correlated, open, w.Code, status)
				}
				if status == http.StatusOK {
					if w.Body.String() != `{"code":"`+code+`"}`+"\n" {
						t.Fatal("incorrect code")
					}
				} else if strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "987654") {
					t.Fatal("error exposed a candidate code")
				}
			}
			for _, open := range []bool{false, true} {
				check(false, open, tc.status, tc.code)
				check(true, open, tc.status, tc.code)
			}
			if tc.name == "conflict" {
				ctx := context.Background()
				if err := storage.DeleteEnvironmentRecord(ctx, "sms", f.record, f.environment); err != nil {
					t.Fatal(err)
				}
				f.record = f.store(t, "sms", "test-run", "@example.test #004201")
				check(false, false, http.StatusOK, "004201")
				check(true, false, http.StatusOK, "004201")
				if err := storage.RevokeProjectRole(ctx, f.project.ID, websession.LocalIssuer, "alice"); err != nil {
					t.Fatal(err)
				}
				check(false, false, http.StatusNotFound, "")
				check(true, false, http.StatusNotFound, "")
			}
		})
	}
}
