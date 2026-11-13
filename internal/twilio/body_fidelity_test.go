package twilio

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestCreateMessagePreservesBodyWhitespace(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local-account"} {
		t.Run(mode, func(t *testing.T) {
			secret := ""
			if mode == "standalone" {
				oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
				config.OpenWorkspace, config.LocalAuth = false, false
				setup()
				t.Cleanup(func() {
					storage.Close()
					config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal
				})
			} else {
				secret, _ = scopedCallbackSetup(t, mode == "open")
			}
			for _, body := range []string{
				"  First line\nSecond line  ",
				"\tرمز التحقق: 123456\r\n\nتابع هنا\u00a0",
				"\n<script>synthetic</script> 🙂\t",
			} {
				form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {body}}
				response := makeRequest(t, "ACsynthetic", form, secret)
				if response.Code != http.StatusCreated {
					t.Fatalf("message creation returned %d", response.Code)
				}
				var result struct {
					SID  string `json:"sid"`
					Body string `json:"body"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.SID == "" || result.Body != body {
					t.Fatal("the response did not preserve the submitted SMS body")
				}
				captured, err := storage.GetSMS(result.SID)
				if err != nil || captured.Body != body {
					t.Fatal("the stored SMS did not preserve the submitted body")
				}
			}
			var messages []storage.SMSMessageSummary
			var err error
			if mode == "standalone" {
				messages, err = storage.ListSMS(0, 100)
			} else {
				messages, err = storage.ListEnvironmentSMS(storage.LegacyEnvironmentID, 0, 100)
			}
			if err != nil || len(messages) != 3 {
				t.Fatal("the expected messages were not captured in their environment")
			}
			blank := makeRequest(t, "ACsynthetic", url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {" \n\t\u00a0"}}, secret)
			if blank.Code != http.StatusBadRequest {
				t.Fatalf("whitespace-only SMS returned %d", blank.Code)
			}
			if mode == "standalone" {
				messages, err = storage.ListSMS(0, 100)
			} else {
				messages, err = storage.ListEnvironmentSMS(storage.LegacyEnvironmentID, 0, 100)
			}
			if err != nil || len(messages) != 3 {
				t.Fatal("a rejected whitespace-only message was captured")
			}
		})
	}
}
