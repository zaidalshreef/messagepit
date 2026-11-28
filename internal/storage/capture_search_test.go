package storage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func capturePageIDs(t *testing.T, ctx context.Context, environmentID, kind, query, timezone, sort string, limit int) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for range 20 {
		page, err := ListEnvironmentCapturePageSorted(ctx, environmentID, kind, query, timezone, sort, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		switch items := page.Messages.(type) {
		case []MessageSummary:
			for _, item := range items {
				ids = append(ids, item.ID)
			}
		case []SMSMessageSummary:
			for _, item := range items {
				ids = append(ids, item.ID)
			}
		case []WebhookRequestSummary:
			for _, item := range items {
				ids = append(ids, item.ID)
			}
		default:
			t.Fatalf("unexpected page items %T", page.Messages)
		}
		if page.NextCursor == "" {
			return ids
		}
		cursor = page.NextCursor
	}
	t.Fatal("pagination did not finish")
	return nil
}

func storeSMSAt(t *testing.T, ctx context.Context, environmentID, from, to, body string, created int64, media ...string) string {
	t.Helper()
	id, err := StoreSMSInEnvironment(ctx, environmentID, from, to, body, "", "", media...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET Created = ? WHERE ID = ?`, created, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func storeWebhookAt(t *testing.T, ctx context.Context, environmentID, method, path, query string, headers map[string][]string, body, contentType, sourceIP string, created int64) string {
	t.Helper()
	id, err := StoreWebhookInEnvironment(ctx, environmentID, method, path, query, headers, []byte(body), contentType, sourceIP)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("webhook_requests")+` SET Created = ? WHERE ID = ?`, created, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func riyadhOrSkip(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		t.Skip("timezone database unavailable")
	}
	return location
}

func TestScopedSMSSearchOperators(t *testing.T) {
	setup("sms_search_operators")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "SMS operators")
	riyadh := riyadhOrSkip(t)
	at := func(day, hour, minute int) int64 {
		return time.Date(2026, 11, day, hour, minute, 0, 0, riyadh).UnixMilli()
	}
	const arabicBody = "رمز التحقق 5678 صالح لمدة خمس دقائق"
	otp := storeSMSAt(t, ctx, environmentID, "+966500000001", "+966511111111", "Your code is 1234", at(20, 8, 0))
	arabic := storeSMSAt(t, ctx, environmentID, "+966500000002", "+966522222222", arabicBody, at(21, 12, 0))
	media := storeSMSAt(t, ctx, environmentID, "+966500000001", "+966533333333", "Photo", at(22, 15, 0), "https://example.test/a.png")
	inbound := storeSMSAt(t, ctx, environmentID, "+966544444444", "+966500000001", "STOP", at(23, 22, 30))
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET Direction = 'inbound' WHERE ID = ?`, inbound); err != nil {
		t.Fatal(err)
	}
	recent := storeSMSAt(t, ctx, environmentID, "+966555555555", "+966566666666", "fresh", time.Now().Add(-5*time.Minute).UnixMilli())
	if err := MarkSMSRead([]string{otp}); err != nil {
		t.Fatal(err)
	}
	arabicLength := utf8.RuneCountInString(arabicBody)
	for query, want := range map[string][]string{
		"from:+966500000001":                     {otp, media},
		"-from:+966500000001":                    {arabic, inbound, recent},
		"to:52222":                               {arabic},
		"body:code":                              {otp},
		"code":                                   {otp},
		"+96653":                                 {media},
		`"Your code"`:                            {otp},
		"Your 1234":                              {otp},
		"Your 5678":                              nil,
		"is:read":                                {otp},
		"is:unread":                              {arabic, media, inbound, recent},
		"is:inbound":                             {inbound},
		"-is:inbound":                            {otp, arabic, media, recent},
		"is:outbound":                            {otp, arabic, media, recent},
		"has:media":                              {media},
		"-has:media":                             {otp, arabic, inbound, recent},
		fmt.Sprintf("longer:%d", arabicLength-1): {arabic},
		fmt.Sprintf("longer:%d", arabicLength):   nil,
		"shorter:5":                              {inbound},
		"longer:bogus":                           {otp, arabic, media, inbound, recent},
		"on:2026-11-20":                          {otp},
		"day:sat before:2026-11-24":              {arabic},
		"day:fri,sun before:2026-11-24":          {otp, media},
		"hour:22-6 before:2026-11-24":            {inbound},
		"after:2026-11-21 before:2026-11-23":     {arabic, media},
		"after:2026-11-21T13:00":                 {media, inbound, recent},
		"newer_than:1h":                          {recent},
		"older_than:1d":                          {otp, arabic, media, inbound},
		"from:+966500000001 has:media":           {media},
		"subject:code":                           nil,
	} {
		if got := capturePageIDs(t, ctx, environmentID, "sms", query, "Asia/Riyadh", "oldest", 2); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestScopedWebhookSearchOperators(t *testing.T) {
	setup("webhook_search_operators")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Webhook operators")
	riyadh := riyadhOrSkip(t)
	at := func(day, hour int) int64 { return time.Date(2026, 11, day, hour, 0, 0, 0, riyadh).UnixMilli() }
	post := storeWebhookAt(t, ctx, environmentID, "POST", "/api/orders", "status=ok", map[string][]string{
		"X-Signature":   {"sig-abc"},
		"Authorization": {"Bearer secret-token"},
	}, `{"order":1}`, "application/json", "10.0.0.1", at(20, 8))
	get := storeWebhookAt(t, ctx, environmentID, "GET", "/health", "", nil, "", "text/plain", "10.0.0.2", at(21, 12))
	del := storeWebhookAt(t, ctx, environmentID, "DELETE", "/api/orders/7", "", map[string][]string{"X-Request-Id": {"req-7"}}, "gone", "text/plain", "192.168.1.9", at(22, 15))
	if err := MarkWebhookRead(get); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]string{
		"method:post":             {post},
		"method:GET,delete":       {get, del},
		"-method:post":            {get, del},
		"method:teapot":           nil,
		"path:/api/orders":        {post, del},
		"path:health":             {get},
		"query:status=ok":         {post},
		"type:json":               {post},
		"-type:json":              {get, del},
		"content-type:text/plain": {get, del},
		"header:x-signature":      {post},
		"header:sig-abc":          {post},
		"header:req-7":            {del},
		"header:authorization":    nil,
		"header:secret-token":     nil,
		"secret-token":            nil,
		"body:order":              {post},
		"ip:192.168":              {del},
		"is:read":                 {get},
		"is:unread":               {post, del},
		"larger:5B":               {post},
		"smaller:5B":              {get, del},
		"on:2026-11-21":           {get},
		"day:fri":                 {post},
		"hour:14-16":              {del},
		"orders":                  {post, del},
		"method:post path:orders": {post},
	} {
		if got := capturePageIDs(t, ctx, environmentID, "webhook", query, "Asia/Riyadh", "oldest", 2); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestSMSAndWebhookPagesSortByTimeAndSize(t *testing.T) {
	setup("capture_sort_channels")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Channel sorting")
	type fixture struct {
		id      string
		created int64
		size    int
	}
	base := time.Now().Add(-time.Hour).UnixMilli()
	var sms []fixture
	// Arabic characters take two bytes, so character order differs from byte order.
	for index, body := range []string{"aaaaaaaaaa", "ببببببب", "ccc", "ddd", "e"} {
		created := base + int64(index)
		sms = append(sms, fixture{storeSMSAt(t, ctx, environmentID, "+966500000009", "+966511111111", body, created), created, utf8.RuneCountInString(body)})
	}
	var hooks []fixture
	for index, size := range []int{400, 100, 250, 250, 0} {
		created := base + int64(index)
		hooks = append(hooks, fixture{storeWebhookAt(t, ctx, environmentID, "POST", "/sort", "", nil, strings.Repeat("x", size), "text/plain", "", created), created, size})
	}
	ordered := func(items []fixture, compare func(a, b fixture) int) []string {
		sorted := slices.Clone(items)
		slices.SortFunc(sorted, compare)
		ids := make([]string, len(sorted))
		for i, item := range sorted {
			ids[i] = item.id
		}
		return ids
	}
	orders := map[string]func(a, b fixture) int{
		"newest":   func(a, b fixture) int { return cmp.Or(cmp.Compare(b.created, a.created), strings.Compare(b.id, a.id)) },
		"oldest":   func(a, b fixture) int { return cmp.Or(cmp.Compare(a.created, b.created), strings.Compare(a.id, b.id)) },
		"largest":  func(a, b fixture) int { return cmp.Or(cmp.Compare(b.size, a.size), strings.Compare(b.id, a.id)) },
		"smallest": func(a, b fixture) int { return cmp.Or(cmp.Compare(a.size, b.size), strings.Compare(a.id, b.id)) },
	}
	for sort, compare := range orders {
		for _, channel := range []struct {
			kind, query string
			items       []fixture
		}{{"sms", "", sms}, {"sms", "+96650000000", sms}, {"webhook", "", hooks}, {"webhook", "/sort", hooks}} {
			if got, want := capturePageIDs(t, ctx, environmentID, channel.kind, channel.query, "UTC", sort, 2), ordered(channel.items, compare); !reflect.DeepEqual(got, want) {
				t.Errorf("%s %q sorted %s: got %v, want %v", channel.kind, channel.query, sort, got, want)
			}
		}
	}
	first, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "sms", "", "UTC", "largest", "", 2)
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first sorted page: %v", err)
	}
	if _, err := ListEnvironmentCapturePageSorted(ctx, environmentID, "sms", "", "UTC", "oldest", first.NextCursor, 2); !errors.Is(err, ErrInvalidCapturePage) {
		t.Errorf("a largest-first cursor continued an oldest-first page: %v", err)
	}
}

func TestEnvironmentSMSAndWebhookFacets(t *testing.T) {
	setup("capture_channel_facets")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Channel facets")
	now := time.Now().UnixMilli()
	first := storeSMSAt(t, ctx, environmentID, "+966500000001", "+966511111111", "one", now-3)
	storeSMSAt(t, ctx, environmentID, "+966500000001", "+966511111111", "two", now-2, "https://example.test/a.png")
	inbound := storeSMSAt(t, ctx, environmentID, "+966522222222", "+966533333333", "three", now-1)
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET Direction = 'inbound' WHERE ID = ?`, inbound); err != nil {
		t.Fatal(err)
	}
	if err := MarkSMSRead([]string{first}); err != nil {
		t.Fatal(err)
	}
	smsFacets, err := EnvironmentSMSFacets(ctx, environmentID, "", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	wantSMS := SMSFacets{
		Total: 3, Unread: 2, Inbound: 1, Outbound: 2, Media: 1,
		Senders:    []AddressFacet{{Address: "+966500000001", Count: 2}, {Address: "+966522222222", Count: 1}},
		Recipients: []AddressFacet{{Address: "+966511111111", Count: 2}, {Address: "+966533333333", Count: 1}},
	}
	if !reflect.DeepEqual(smsFacets, wantSMS) {
		t.Errorf("SMS facets: got %+v, want %+v", smsFacets, wantSMS)
	}
	if filtered, err := EnvironmentSMSFacets(ctx, environmentID, "is:inbound", "UTC"); err != nil || filtered.Total != 1 || filtered.Inbound != 1 {
		t.Errorf("filtered SMS facets: %+v %v", filtered, err)
	}

	storeWebhookAt(t, ctx, environmentID, "POST", "/a", "", nil, "{}", "application/json", "", now-3)
	read := storeWebhookAt(t, ctx, environmentID, "post", "/a", "", nil, "{}", "application/json", "", now-2)
	storeWebhookAt(t, ctx, environmentID, "GET", "/b", "", nil, "", "text/plain", "", now-1)
	if err := MarkWebhookRead(read); err != nil {
		t.Fatal(err)
	}
	hookFacets, err := EnvironmentWebhookFacets(ctx, environmentID, "", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	wantHooks := WebhookFacets{
		Total: 3, Unread: 2,
		Methods:      []ValueFacet{{Value: "POST", Count: 2}, {Value: "GET", Count: 1}},
		Paths:        []ValueFacet{{Value: "/a", Count: 2}, {Value: "/b", Count: 1}},
		ContentTypes: []ValueFacet{{Value: "application/json", Count: 2}, {Value: "text/plain", Count: 1}},
	}
	if !reflect.DeepEqual(hookFacets, wantHooks) {
		t.Errorf("webhook facets: got %+v, want %+v", hookFacets, wantHooks)
	}

	empty := newSearchTestEnvironment(t, ctx, "Empty channel facets")
	if facets, err := EnvironmentSMSFacets(ctx, empty, "", "UTC"); err != nil || facets.Senders == nil || facets.Recipients == nil {
		t.Errorf("empty SMS facets: %+v %v", facets, err)
	}
	if facets, err := EnvironmentWebhookFacets(ctx, empty, "", "UTC"); err != nil || facets.Methods == nil || facets.Paths == nil || facets.ContentTypes == nil {
		t.Errorf("empty webhook facets: %+v %v", facets, err)
	}
	if _, err := EnvironmentSMSFacets(ctx, "", "", "UTC"); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Errorf("SMS facets without an environment: %v", err)
	}
	if _, err := EnvironmentWebhookFacets(ctx, "", "", "UTC"); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Errorf("webhook facets without an environment: %v", err)
	}
}
