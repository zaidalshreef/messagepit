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
		{"unrelated number", "رمز الدخول سيتغير. رقم الطلب 123456", "", http.StatusNotFound},
		{"later valid label", "رمز الدخول سيتغير. رقم الطلب 123456؛ رمز التأكيد: 654321", "654321", http.StatusOK},
		{"later conflicting labels", "رمز الدخول سيتغير؛ رمز التأكيد: 654321؛ OTP: 987654", "", http.StatusConflict},
		{"alphanumeric before valid", "رمز الدخول: ABC-123456؛ OTP: 654321", "", http.StatusUnprocessableEntity},
		{"unknown connector before footer", "رمز الدخول خلال دقيقتين: 123456\n@example.test #654321", "", http.StatusUnprocessableEntity},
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
				if status != http.StatusOK && (strings.Contains(w.Body.String(), "004201") || strings.Contains(w.Body.String(), "987654") || strings.Contains(w.Body.String(), "123456") || strings.Contains(w.Body.String(), "654321")) {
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

func TestArabicLabelEmailFollowingCodeDirectAndCorrelated(t *testing.T) {
	f := newVerificationFixture(t, "messages", "رمز الدخول قادم following code: 654321")
	for _, correlated := range []bool{false, true} {
		w := httptest.NewRecorder()
		if correlated {
			EnvironmentCorrelationCode(w, f.request(true, nil))
		} else {
			EnvironmentVerificationCode(w, f.request(false, nil))
		}
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != "{\"code\":\"654321\"}\n" {
			t.Fatalf("correlated=%t returned %d", correlated, w.Code)
		}
	}
}
