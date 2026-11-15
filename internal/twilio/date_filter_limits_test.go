package twilio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMSDateFiltersBoundInputAndPreserveNormalTimestamps(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	config.TwilioCallbackDelay = 0
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{AccountSID: account, From: "sender", To: "recipient", Body: "synthetic", MediaURLs: []string{"https://example.test/one", "https://example.test/two"}})
			if err != nil {
				t.Fatal(err)
			}
			f.capture(t, f.env, account, "sender", "recipient", "synthetic")
			day := time.Now().UTC().Format(time.DateOnly)
			longValue := day + "T00:00:00." + strings.Repeat("1234567890", 10000) + "Z"
			maxValue := day + "T00:00:00." + strings.Repeat("0", 43) + "Z"
			if len(maxValue) != 64 {
				t.Fatal("invalid boundary fixture")
			}
			endpoints := []struct {
				name string
				call func(string) *httptest.ResponseRecorder
			}{
				{"DateCreated", func(query string) *httptest.ResponseRecorder {
					return mediaRequest(f, account, id, "", query, f.viewer, f.env, "list")
				}},
				{"DateSent", func(query string) *httptest.ResponseRecorder {
					return f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json?"+query, f.viewer, f.env)
				}},
			}
			for _, endpoint := range endpoints {
				t.Run(endpoint.name, func(t *testing.T) {
					for _, tc := range []struct{ key, value string }{
						{endpoint.name, longValue}, {endpoint.name + "<", longValue}, {endpoint.name + ">", longValue},
						{endpoint.name, "<=" + longValue}, {endpoint.name, ">=" + longValue},
						{endpoint.name, maxValue[:len(maxValue)-1] + "0Z"},
						{endpoint.name, ">=" + maxValue},
					} {
						query := url.Values{tc.key: {tc.value}, "PageSize": {"1"}}.Encode()
						response := endpoint.call(query)
						if response.Code != http.StatusBadRequest || len(response.Body.Bytes()) > 1024 || strings.Contains(response.Body.String(), tc.value) {
							t.Fatalf("oversized date filter returned %d or echoed the value (body %d bytes)", response.Code, response.Body.Len())
						}
					}
					for _, value := range []string{day, day + "T23:59:59.123456789+03:00", maxValue, ">=" + day + "T00:00:00.123Z"} {
						response := endpoint.call(url.Values{endpoint.name: {value}, "PageSize": {"1"}}.Encode())
						if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), url.QueryEscape(value)) {
							t.Fatalf("bounded timestamp returned %d or was not preserved", response.Code)
						}
					}
				})
			}
		})
	}
}

func TestSMSDateFiltersRejectInvalidRFC3339Offsets(t *testing.T) {
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			id := f.capture(t, f.env, account, "sender", "recipient", "synthetic")
			endpoints := []struct {
				name string
				call func(string) *httptest.ResponseRecorder
			}{
				{"DateCreated", func(query string) *httptest.ResponseRecorder {
					return mediaRequest(f, account, id, "", query, f.viewer, f.env, "list")
				}},
				{"DateSent", func(query string) *httptest.ResponseRecorder {
					return f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json?"+query, f.viewer, f.env)
				}},
			}
			for _, endpoint := range endpoints {
				t.Run(endpoint.name, func(t *testing.T) {
					for _, value := range []string{
						"2024-01-10T12:34:56+24:00", "2024-01-10T12:34:56-24:00",
						"2024-01-10T12:34:56+05:60", "2024-01-10T12:34:56-05:60",
					} {
						for _, suffix := range []string{"", "<", ">"} {
							response := endpoint.call(url.Values{endpoint.name + suffix: {value}}.Encode())
							if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), value) {
								t.Fatalf("invalid offset %s returned %d or echoed input", value, response.Code)
							}
						}
					}
					for _, value := range []string{"2024-01-10T12:34:56Z", "2024-01-10T12:34:56.123456789+05:30", "2024-01-10T12:34:56+23:59", "2024-01-10T12:34:56-23:59"} {
						response := endpoint.call(url.Values{endpoint.name: {value}}.Encode())
						if response.Code != http.StatusOK {
							t.Fatalf("valid offset %s returned %d", value, response.Code)
						}
					}
				})
			}
		})
	}
}
