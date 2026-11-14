package postmark

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

const localBodyLimit = 5 << 20

func sizeFixture(field, value string) string {
	encoded, _ := json.Marshal(value)
	return `{"From":"sender@example.test","To":"recipient@example.test","` + field + `":` + string(encoded) + `}`
}

func TestOutboundBodySizeBoundaries(t *testing.T) {
	for _, field := range []string{"TextBody", "HtmlBody"} {
		t.Run(field, func(t *testing.T) {
			for _, tc := range []struct {
				name, value string
				accepted    bool
			}{
				{"at limit", strings.Repeat("x", localBodyLimit), true},
				{"one byte over", strings.Repeat("x", localBodyLimit+1), false},
				{"utf8 bytes at limit", strings.Repeat("م", localBodyLimit/2), true},
				{"utf8 bytes over limit", strings.Repeat("م", localBodyLimit/2) + "x", false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					_, _, err := prepare([]byte(sizeFixture(field, tc.value)), "")
					if (err == nil) != tc.accepted {
						t.Fatalf("body boundary accepted=%v: %v", err == nil, err)
					}
				})
			}
		})
	}
}

func TestOutboundEncodedMessageSizeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		size     int
		accepted bool
	}{
		{7662000, true},
		{7662600, false},
	} {
		content := base64.StdEncoding.EncodeToString(make([]byte, tc.size))
		body := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"body","Attachments":[{"Name":"sample.dat","ContentType":"application/octet-stream","Content":"` + content + `"}]}`
		capture, _, err := prepare([]byte(body), "")
		if (err == nil) != tc.accepted {
			t.Fatalf("attachment size %d accepted=%v: %v", tc.size, err == nil, err)
		}
		if tc.accepted && (len(capture.Body) > 10<<20 || len(capture.Body) < (10<<20)-2048) {
			t.Fatalf("accepted MIME is not close to the limit: %d bytes", len(capture.Body))
		}
	}
	part := strings.Repeat("x", 4<<20)
	twoBodies := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"` + part + `","HtmlBody":"` + part + `"}`
	if _, _, err := prepare([]byte(twoBodies), ""); err == nil {
		t.Fatal("two individually valid bodies exceeded the encoded message limit")
	}
}

func TestOutboundBodyAtLimitIsCaptured(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	value := strings.Repeat("x", localBodyLimit)
	if w := f.request("/email", sizeFixture("TextBody", value), f.writer); w.Code != http.StatusOK {
		t.Fatalf("boundary send returned %d", w.Code)
	}
	items, err := storage.List(0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("boundary capture count=%d, err=%v", len(items), err)
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.Text != value {
		t.Fatal("boundary capture lost its text")
	}
}

func TestOutboundSizeBatchIsolation(t *testing.T) {
	f := newValidationFixture(t, "local")
	config.ScopedEmailCallbackPolicyFile = ""
	valid := sizeFixture("TextBody", "small synthetic body")
	tooLong := sizeFixture("TextBody", strings.Repeat("x", localBodyLimit+1))
	attachment := base64.StdEncoding.EncodeToString(make([]byte, 8<<20))
	tooLarge := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"body","Attachments":[{"Name":"sample.dat","ContentType":"application/octet-stream","Content":"` + attachment + `"}]}`
	if w := f.request("/email", tooLong, f.writer); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized single body returned %d", w.Code)
	}
	f.assertEmpty(t)
	if w := f.request("/email", valid, f.writer, "true"); w.Code != http.StatusOK {
		t.Fatalf("valid dry run returned %d", w.Code)
	}
	if w := f.request("/email", tooLong, f.writer, "true"); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized dry run returned %d", w.Code)
	}
	f.assertEmpty(t)
	batch := `[` + valid + `,` + tooLong + `,` + tooLarge + `,` + valid + `]`
	w := f.request("/email/batch", batch, f.writer)
	var results []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 4 || results[0].ErrorCode != 0 || results[1].ErrorCode != 300 || results[2].ErrorCode != 300 || results[3].ErrorCode != 0 {
		t.Fatalf("mixed batch returned %d: %s", w.Code, w.Body.String())
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("valid batch items captured=%d, err=%v", len(items), err)
	}
	other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
	if err != nil || len(other) != 0 {
		t.Fatal("batch crossed environments")
	}
	if w := f.request("/email", valid, f.viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer send returned %d", w.Code)
	}
}
