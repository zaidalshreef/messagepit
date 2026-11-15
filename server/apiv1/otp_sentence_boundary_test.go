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

func TestOTPSentenceBoundaryScopedAPI(t *testing.T) {
	for _, tc := range []struct{ channel, unrelated string }{
		{"sms", "Your OTP expired. Order number: 123456"},
		{"messages", "رمز التحقق سيتغير. رقم الطلب 123456"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			ctx := context.Background()
			f := newVerificationFixture(t, tc.channel, tc.unrelated)
			check := func(target verificationFixture, correlated bool, status int, code string) {
				t.Helper()
				w := httptest.NewRecorder()
				if correlated {
					EnvironmentCorrelationCode(w, target.request(true, nil))
				} else {
					EnvironmentVerificationCode(w, target.request(false, nil))
				}
				if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("correlated=%t returned %d, want %d", correlated, w.Code, status)
				}
				if status == http.StatusOK {
					if w.Body.String() != `{"code":"`+code+`"}`+"\n" {
						t.Fatal("wrong selected code")
					}
				} else if strings.Contains(w.Body.String(), "123456") || strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "987654") {
					t.Fatal("error exposed candidate code")
				}
			}

			check(f, false, http.StatusNotFound, "")
			check(f, true, http.StatusNotFound, "")
			f.record = f.store(t, tc.channel, "test-run", "OTP: ٠٠٤٢٠١")
			check(f, false, http.StatusOK, "004201")
			check(f, true, http.StatusOK, "004201")
			conflict := f.store(t, tc.channel, "test-run", "OTP: 987654")
			check(f, true, http.StatusConflict, "")
			kind := tc.channel
			if kind == "messages" {
				kind = "email"
			}
			if err := storage.DeleteEnvironmentRecord(ctx, kind, conflict, f.environment); err != nil {
				t.Fatal(err)
			}
			check(f, true, http.StatusOK, "004201")

			other, err := storage.CreateProjectEnvironment(ctx, f.project.ID, "Other")
			if err != nil {
				t.Fatal(err)
			}
			otherFixture := f
			otherFixture.environment = other.ID
			check(otherFixture, false, http.StatusNotFound, "")
			check(otherFixture, true, http.StatusNotFound, "")
			if err := storage.RevokeProjectRole(ctx, f.project.ID, websession.LocalIssuer, "alice"); err != nil {
				t.Fatal(err)
			}
			check(f, false, http.StatusNotFound, "")
			check(f, true, http.StatusNotFound, "")
		})
	}
}
