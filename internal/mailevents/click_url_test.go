package mailevents

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidClickURL(t *testing.T) {
	for index, tc := range []struct {
		value string
		valid bool
	}{
		{DefaultClickURL, true},
		{"http://localhost:8080/path?token=synthetic#part", true},
		{"https://example.test/a%20b?q=hello%20world", true},
		{"HTTPS://example.test/path", true},
		{"", false},
		{"/relative", false},
		{"ftp://example.test/path", false},
		{"https:///missing-host", false},
		{"https://user:synthetic@example.test/", true},
		{"https://example.test/a b", false},
		{"https://example.test/\npath", false},
		{"https://example.test/%0apath", false},
		{"https://example.test/\u00a0path", false},
		{"https://example.test/%zz", false},
		{"https://example.test/" + strings.Repeat("x", 2049), false},
	} {
		if got := ValidClickURL(tc.value); got != tc.valid {
			t.Errorf("case %d: got %v, want %v", index, got, tc.valid)
		}
	}
}

func TestPrepareUsesClickURLOnlyForClickEvents(t *testing.T) {
	const selected = "https://example.test/verify?token=synthetic"
	for _, tc := range []struct {
		name, scenario, url, want string
	}{
		{"default", ScenarioClick, "", DefaultClickURL},
		{"explicit", ScenarioClick, selected, selected},
		{"userinfo", ScenarioClick, "https://user:synthetic@example.test/", "https://user:synthetic@example.test/"},
		{"implicit scenario", "", selected, selected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events, err := Prepare(Message{Email: "click@example.test", Scenario: tc.scenario, ClickURL: tc.url})
			if err != nil || len(events) != 4 {
				t.Fatalf("prepare returned %d events, %v", len(events), err)
			}
			var payload []map[string]any
			if err := json.Unmarshal(events[3].Body, &payload); err != nil || len(payload) != 1 || payload[0]["url"] != tc.want {
				t.Fatalf("click URL not retained: %v", err)
			}
		})
	}
	for _, tc := range []Message{
		{Scenario: ScenarioOpen, ClickURL: selected},
		{Scenario: ScenarioClick, ClickURL: "javascript:alert(1)"},
	} {
		if _, err := Prepare(tc); err == nil {
			t.Fatal("invalid click URL or non-click override was accepted")
		}
	}
}
