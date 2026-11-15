package emailcallback

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestObjectEngagementPayloads(t *testing.T) {
	source := &storage.EmailEventSource{
		Raw:       []byte("From: Sender <sender@example.test>\r\nTo: hidden@example.test\r\nMessage-ID: <original@example.test>\r\nSubject: Synthetic subject\r\n\r\nprivate-body"),
		MessageID: "original@example.test",
		Metadata:  storage.Metadata{CaptureMetadata: map[string]string{"order": "42"}},
		Tags:      []string{"release"},
	}
	const recipient = "selected@example.test"
	const selectedLink = "https://user:synthetic@example.test/verify?token=synthetic"
	for _, scenario := range []string{
		mailevents.ScenarioOpen, mailevents.ScenarioClick, mailevents.ScenarioSpamReport,
		mailevents.ScenarioUnsubscribe, mailevents.ScenarioGroupResubscribe,
	} {
		t.Run(scenario, func(t *testing.T) {
			link := ""
			if scenario == mailevents.ScenarioClick {
				link = selectedLink
			}
			event, err := prepareObjectEmailEvent(source, 23, recipient, scenario, link)
			if err != nil || event.Name != scenario || event.Format != mailevents.FormatObject {
				t.Fatalf("prepare event: %v", err)
			}
			var body map[string]any
			if err := json.Unmarshal(event.Body, &body); err != nil {
				t.Fatalf("decode event: %v", err)
			}
			if strings.Contains(string(event.Body), "private-body") || strings.Contains(string(event.Body), "hidden@example.test") {
				t.Fatal("event exposed source content or another recipient")
			}
			metadata := map[string]any{"order": "42"}
			switch scenario {
			case mailevents.ScenarioOpen, mailevents.ScenarioClick:
				if _, exists := body["ServerID"]; exists {
					t.Fatal("engagement payload unexpectedly contains ServerID")
				}
				if body["MessageStream"] != "outbound" || body["MessageID"] != source.MessageID || body["Recipient"] != recipient || body["Tag"] != "release" || !reflect.DeepEqual(body["Metadata"], metadata) || body["Platform"] != "Unknown" || body["UserAgent"] != "" {
					t.Fatal("engagement identity or synthetic device fields are incorrect")
				}
				client := map[string]any{"Name": "", "Company": "", "Family": ""}
				geo := map[string]any{"CountryISOCode": "", "Country": "", "RegionISOCode": "", "Region": "", "City": "", "Zip": "", "Coords": "", "IP": ""}
				if !reflect.DeepEqual(body["Client"], client) || !reflect.DeepEqual(body["OS"], client) || !reflect.DeepEqual(body["Geo"], geo) {
					t.Fatal("synthetic client or location fields are incorrect")
				}
				if _, err := time.Parse(time.RFC3339Nano, body["ReceivedAt"].(string)); err != nil {
					t.Fatalf("invalid engagement timestamp: %v", err)
				}
				if scenario == mailevents.ScenarioOpen {
					if body["RecordType"] != "Open" || body["FirstOpen"] != true || body["ReadSeconds"] != float64(0) {
						t.Fatal("open fields are incorrect")
					}
					if _, exists := body["OriginalLink"]; exists {
						t.Fatal("open event contains a click link")
					}
				} else if body["RecordType"] != "Click" || body["ClickLocation"] != "HTML" || body["OriginalLink"] != selectedLink {
					t.Fatal("click fields are incorrect")
				}
			case mailevents.ScenarioSpamReport:
				if body["RecordType"] != "SpamComplaint" || body["Type"] != "SpamComplaint" || body["TypeCode"] != float64(100001) || body["Inactive"] != true || body["CanActivate"] != false || body["Email"] != recipient || body["From"] != "sender@example.test" || body["Subject"] != "Synthetic subject" || body["ServerID"] != float64(23) {
					t.Fatal("spam complaint fields are incorrect")
				}
				if _, exists := body["Content"]; exists {
					t.Fatal("complaint exposed source content")
				}
			case mailevents.ScenarioUnsubscribe, mailevents.ScenarioGroupResubscribe:
				if body["RecordType"] != "SubscriptionChange" || body["ServerID"] != float64(23) || body["Recipient"] != recipient {
					t.Fatal("subscription identity is incorrect")
				}
				if scenario == mailevents.ScenarioUnsubscribe {
					if body["Origin"] != "Recipient" || body["SuppressSending"] != true || body["SuppressionReason"] != "ManualSuppression" || body["MessageID"] != source.MessageID || body["Tag"] != "release" || !reflect.DeepEqual(body["Metadata"], metadata) {
						t.Fatal("unsubscribe fields are incorrect")
					}
				} else {
					if body["Origin"] != "Admin" || body["SuppressSending"] != false || !reflect.DeepEqual(body["Metadata"], map[string]any{}) {
						t.Fatal("reactivation fields are incorrect")
					}
					for _, field := range []string{"MessageID", "Tag", "SuppressionReason"} {
						if value, ok := body[field]; !ok || value != nil {
							t.Fatalf("reactivation %s must be null", field)
						}
					}
				}
			}
		})
	}
	defaultClick, err := prepareObjectEmailEvent(source, 23, recipient, mailevents.ScenarioClick, "")
	var body map[string]any
	if err != nil || json.Unmarshal(defaultClick.Body, &body) != nil || body["OriginalLink"] != mailevents.DefaultClickURL {
		t.Fatal("default click link was not retained")
	}
	for _, tc := range []struct{ scenario, link string }{
		{mailevents.ScenarioOpen, selectedLink},
		{mailevents.ScenarioClick, "javascript:invalid"},
	} {
		if _, err := prepareObjectEmailEvent(source, 23, recipient, tc.scenario, tc.link); !errors.Is(err, ErrEventSimulationInvalid) {
			t.Fatalf("invalid event options accepted: %v", err)
		}
	}
}

func TestSimulatedClickOptionsDoNotFetchLinks(t *testing.T) {
	var linkRequests atomic.Int32
	linkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		linkRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer linkServer.Close()
	link := linkServer.URL + "/verify?token=synthetic"
	received := make(chan []byte, 5)
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- body
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	record := fixture.capture(t)
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	actor := openIncomingActor()
	for _, format := range []string{"object", "array"} {
		if _, err := SimulateEmailEventsWithOptions(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "click", format, link); err != nil {
			t.Fatalf("queue %s click: %v", format, err)
		}
	}
	for _, tc := range []struct{ scenario, format, link string }{
		{"open", "object", link},
		{"click", "object", "javascript:invalid"},
		{"open", "array", link},
	} {
		if _, err := SimulateEmailEventsWithOptions(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", tc.scenario, tc.format, tc.link); !errors.Is(err, ErrEventSimulationInvalid) {
			t.Fatalf("invalid options were accepted: %v", err)
		}
	}
	Start()
	var objectClick, arrayClick bool
	for range 5 {
		select {
		case body := <-received:
			var object map[string]any
			if json.Unmarshal(body, &object) == nil && object["RecordType"] == "Click" {
				objectClick = object["OriginalLink"] == link
				continue
			}
			var events []map[string]any
			if json.Unmarshal(body, &events) == nil && len(events) == 1 && events[0]["event"] == "click" {
				arrayClick = events[0]["url"] == link
			}
		case <-time.After(8 * time.Second):
			t.Fatal("simulated click events did not arrive")
		}
	}
	if !objectClick || !arrayClick || linkRequests.Load() != 0 {
		t.Fatal("click payload was wrong or the selected link was fetched")
	}
}
