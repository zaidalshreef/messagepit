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

func TestArabicLabelOTPDirectAndCorrelated(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"unique", "وبرمز الدخول: ٠٠٤٢٠١", "004201", http.StatusOK},
		{"ambiguous", "رمز الأمان: 004201؛ رمز التأكيد: 987654", "", http.StatusConflict},
		{"unsupported", "رمز المصادقة: 004-201", "", http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerificationFixture(t, "sms", tc.body)
			check := func(correlated bool, status int) {
				t.Helper()
				w := httptest.NewRecorder()
				if correlated {
					EnvironmentCorrelationCode(w, f.request(true, nil))
				} else {
					EnvironmentVerificationCode(w, f.request(false, nil))
				}
				if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("correlated=%t returned %d, want %d", correlated, w.Code, status)
				}
				if status == http.StatusOK && w.Body.String() != `{"code":"`+tc.code+`"}`+"\n" {
					t.Fatal("the selected code changed")
				}
				if status != http.StatusOK && (strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "987654")) {
					t.Fatal("an error exposed candidate codes")
				}
			}
			check(false, tc.status)
			check(true, tc.status)
			if err := storage.RevokeProjectRole(context.Background(), f.project.ID, websession.LocalIssuer, "alice"); err != nil {
				t.Fatal(err)
			}
			check(false, http.StatusNotFound)
			check(true, http.StatusNotFound)
		})
	}
}
