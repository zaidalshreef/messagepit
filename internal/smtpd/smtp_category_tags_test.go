package smtpd

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"net/textproto"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPCategoriesAppearAsEmailTags(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldPlus := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.TagsDisablePlus = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldPlus
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.TagsDisablePlus = filepath.Join(t.TempDir(), "smtp-categories.db"), "", mode == "local", mode == "open", 0, true, true
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var environments []string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic SMTP categories")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"Allowed", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					items, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(items) != 1 {
						t.Fatal("missing synthetic environment")
					}
					environments = append(environments, items[0].ID)
				}
			}
			var token *storage.ServiceToken
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(ctx, environments[0], "synthetic SMTP", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				credential, err := serviceauth.Authenticate(ctx, secret)
				if err != nil {
					t.Fatal(err)
				}
				token = &credential
			}
			for _, tc := range []struct {
				name, headers string
				want          []string
				unavailable   bool
			}{
				{"single", "X-SMTPAPI: {\"category\":\"smtp-single\",\"unique_args\":{\"id\":\"synthetic\"}}\r\n", []string{"smtp-single"}, false},
				{"list", "x-smtpapi: {\"category\":[\"Case\",\"case\",\"مرحبا / <literal>\"]}\r\n", []string{"Case", "case", "مرحبا / <literal>"}, false},
				{"folded", "X-SMTPAPI: {\"category\":\r\n [\"folded-category\"]}\r\n", []string{"folded-category"}, false},
				{"coexist", "X-PM-Tag: shared\r\nX-SMTPAPI: {\"category\":[\"shared\",\"other-category\"]}\r\n", []string{"shared", "other-category"}, false},
				{"invalid categories", "X-PM-Tag: fallback\r\nX-SMTPAPI: {\"category\":[\"bad\",\"bad\"]}\r\n", []string{"fallback"}, true},
				{"invalid primary", "X-PM-Tag: first\r\nX-PM-Tag: second\r\nX-SMTPAPI: {\"category\":\"still-valid\"}\r\n", []string{"still-valid"}, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP categories\r\n" + tc.headers + "\r\nSynthetic body\r\n")
					environment := ""
					if mode != "standalone" {
						environment = environments[0]
					}
					id, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, body, nil, environment, token)
					if err != nil {
						t.Fatal(err)
					}
					message, err := storage.ReadMessage(id)
					if err != nil || message.CaptureTagsUnavailable != tc.unavailable || len(message.Tags) != len(tc.want) {
						t.Fatalf("SMTP categories were not retained: %v", err)
					}
					for _, tag := range tc.want {
						if !slices.Contains(message.Tags, tag) {
							t.Fatalf("missing literal category %q", tag)
						}
					}
					raw, err := storage.GetMessageRaw(id)
					if err != nil || !strings.Contains(strings.ToLower(string(raw)), "x-smtpapi:") {
						t.Fatal("original category header was not retained")
					}
					quoted, _ := json.Marshal(tc.want[len(tc.want)-1])
					query := "tag-exact:" + string(quoted)
					var matches []storage.MessageSummary
					if mode == "standalone" {
						matches, _, err = storage.Search(query, "", 0, 0, 20)
					} else {
						matches, _, err = storage.SearchEnvironmentMessages(environments[0], query, "", 0, 0, 20)
						if hidden, _, hiddenErr := storage.SearchEnvironmentMessages(environments[1], query, "", 0, 0, 20); hiddenErr != nil || len(hidden) != 0 {
							t.Fatal("category filter crossed environments")
						}
					}
					if err != nil || !slices.ContainsFunc(matches, func(item storage.MessageSummary) bool { return item.ID == id }) {
						t.Fatal("category did not match the exact tag filter")
					}
				})
			}
		})
	}
}

func TestSMTPApplicationCategoryBoundaries(t *testing.T) {
	withHeaders := func(categories []string, primary ...string) mail.Header {
		header := mail.Header{}
		if categories != nil {
			header[textproto.CanonicalMIMEHeaderKey("X-SMTPAPI")] = categories
		}
		if primary != nil {
			header[textproto.CanonicalMIMEHeaderKey("X-PM-Tag")] = primary
		}
		return header
	}
	many := make([]string, 20)
	for i := range many {
		many[i] = fmt.Sprintf("tag-%02d", i)
	}
	list, _ := json.Marshal(many)
	large := make([]string, 8)
	for i := range large {
		large[i] = strings.Repeat("ش", 999) + string(rune('ا'+i))
	}
	largeJSON, _ := json.Marshal(large)
	prefix, suffix := `{"category":"boundary","extra":"`, `"}`
	atLimit := prefix + strings.Repeat("x", (32<<10)-len(prefix)-len(suffix)) + suffix
	for _, tc := range []struct {
		name        string
		headers     mail.Header
		want        []string
		unavailable bool
	}{
		{"absent", withHeaders(nil), nil, false},
		{"empty header", withHeaders([]string{""}), nil, false},
		{"other fields", withHeaders([]string{`{"unique_args":{"id":"synthetic"}}`}), nil, false},
		{"empty list", withHeaders([]string{`{"category":[]}`}), nil, false},
		{"single", withHeaders([]string{`{"category":"one"}`}), []string{"one"}, false},
		{"escaped key and surrogate pair", withHeaders([]string{`{"\u0063ategory":"\ud83d\ude00"}`}), []string{"😀"}, false},
		{"case variants", withHeaders([]string{`{"category":["Case","case"]}`}), []string{"Case", "case"}, false},
		{"same tag in both sources", withHeaders([]string{`{"category":["shared","another"]}`}, "shared"), []string{"shared", "another"}, false},
		{"invalid primary preserves categories", withHeaders([]string{`{"category":"valid"}`}, "first", "second"), []string{"valid"}, true},
		{"invalid categories preserve primary", withHeaders([]string{`{"category":["bad","bad"]}`}, "existing"), []string{"existing"}, true},
		{"twenty categories", withHeaders([]string{`{"category":` + string(list) + `}`}), many, false},
		{"combined tag limit preserves primary", withHeaders([]string{`{"category":` + string(list) + `}`}, "existing"), []string{"existing"}, true},
		{"combined byte limit preserves primary", withHeaders([]string{`{"category":` + string(largeJSON) + `}`}, "existing"), []string{"existing"}, true},
		{"header size limit", withHeaders([]string{atLimit}), []string{"boundary"}, false},
		{"oversized header", withHeaders([]string{atLimit + " "}, "existing"), []string{"existing"}, true},
		{"repeated header", withHeaders([]string{`{"category":"first"}`, `{"category":"second"}`}, "existing"), []string{"existing"}, true},
		{"duplicate key", withHeaders([]string{`{"category":"first","category":"second"}`}), nil, true},
		{"case variant duplicate key", withHeaders([]string{`{"category":"first","CATEGORY":"second"}`}), nil, true},
		{"escaped duplicate key", withHeaders([]string{`{"category":"first","\u0063ategory":"second"}`}), nil, true},
		{"malformed object", withHeaders([]string{`{"category":["broken"`}), nil, true},
		{"trailing value", withHeaders([]string{`{"category":"one"} {}`}), nil, true},
		{"array root", withHeaders([]string{`["one"]`}), nil, true},
		{"null category", withHeaders([]string{`{"category":null}`}), nil, true},
		{"number category", withHeaders([]string{`{"category":1}`}), nil, true},
		{"null entry", withHeaders([]string{`{"category":["one",null]}`}), nil, true},
		{"empty category", withHeaders([]string{`{"category":""}`}), nil, true},
		{"blank category", withHeaders([]string{`{"category":["  "]}`}), nil, true},
		{"control category", withHeaders([]string{`{"category":"before\u0000after"}`}), nil, true},
		{"unpaired surrogate", withHeaders([]string{`{"category":"\ud800"}`}), nil, true},
		{"invalid UTF-8", withHeaders([]string{"{\"category\":\"" + string([]byte{0xff}) + "\"}"}), nil, true},
		{"too long", withHeaders([]string{`{"category":"` + strings.Repeat("x", 1001) + `"}`}), nil, true},
		{"duplicate category", withHeaders([]string{`{"category":["same","same"]}`}), nil, true},
		{"too many categories", withHeaders([]string{`{"category":` + string(mustCategoryJSON(t, append(many, "extra"))) + `}`}), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tags, unavailable := smtpApplicationTags(tc.headers)
			if !reflect.DeepEqual(tags, tc.want) || unavailable != tc.unavailable {
				t.Fatalf("tags=%v unavailable=%v", tags, unavailable)
			}
		})
	}
}

func mustCategoryJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
