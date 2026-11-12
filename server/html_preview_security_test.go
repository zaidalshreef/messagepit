package server

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/server/apiv1"
	"github.com/gorilla/mux"
)

func TestMessageHTMLPreviewIsSandboxed(t *testing.T) {
	setup()
	defer storage.Close()
	previousCSP := config.ContentSecurityPolicy
	config.ContentSecurityPolicy = "default-src 'self'; script-src 'self'; img-src 'self' data:;"
	t.Cleanup(func() { config.ContentSecurityPolicy = previousCSP })

	email := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic preview\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<!doctype html><html><head><meta name=\"referrer\" content=\"unsafe-url\"></head><body><p>Synthetic preview</p><form action=\"/auth/logout\" method=\"post\"><button>Open report</button></form><a href=\"https://example.test\">Example</a></body></html>")
	id, err := storage.Store(&email, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "?embed=1"} {
		t.Run("query="+query, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/view/"+id+".html"+query, nil)
			r = mux.SetURLVars(r, map[string]string{"id": id})
			w := httptest.NewRecorder()
			middleWareFunc(apiv1.GetMessageHTML)(w, r)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Synthetic preview") {
				t.Fatalf("HTML preview was not rendered: status %d", w.Code)
			}
			policies := w.Header().Values("Content-Security-Policy")
			sandboxed, noForms, restrictedScripts, scriptsEnabled := false, false, false, false
			for _, policy := range policies {
				for _, directive := range strings.Split(policy, ";") {
					fields := strings.Fields(directive)
					if len(fields) == 0 {
						continue
					}
					switch fields[0] {
					case "sandbox":
						sandboxed = true
						for _, option := range fields[1:] {
							if option == "allow-forms" {
								t.Fatal("preview sandbox permits forms")
							}
							if option == "allow-scripts" {
								scriptsEnabled = true
							}
						}
					case "form-action":
						noForms = len(fields) == 2 && fields[1] == "'none'"
					case "script-src":
						if len(fields) == 2 && strings.HasPrefix(fields[1], "'sha256-") {
							restrictedScripts = true
						}
					}
				}
			}
			if !sandboxed || !noForms || !restrictedScripts {
				t.Fatal("HTML preview lacks its form and script restrictions")
			}
			if scriptsEnabled != (query == "?embed=1") {
				t.Fatal("scripts are not limited to the embedded preview")
			}
			if query == "?embed=1" {
				match := regexp.MustCompile(`(?s)<script nonce="([^"]+)">(.*?)</script>`).FindStringSubmatch(w.Body.String())
				if len(match) != 3 || !strings.Contains(strings.Join(policies, ";"), "'nonce-"+match[1]+"'") || !strings.Contains(match[2], "messageHeight") {
					t.Fatal("embedded preview lost its nonce-protected resize script")
				}
				scriptHash := sha256.Sum256([]byte(match[2]))
				if !strings.Contains(strings.Join(policies, ";"), "'sha256-"+base64.StdEncoding.EncodeToString(scriptHash[:])+"'") {
					t.Fatal("embedded resize script does not match the restricted script policy")
				}
			}
		})
	}
}
