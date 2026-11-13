package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type retentionInterceptKey struct{}

func TestRqliteAutomaticPruneDoesNotUseStaleSelection(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_RETENTION_TEST") != "1" {
		t.Skip("requires an explicitly enabled isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("the rqlite fixture must use its isolated loopback node")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	var freshID string
	var armed, injected atomic.Bool
	var observedMu sync.Mutex
	var observed []string
	mutation := make(chan error, 1)
	deleteFresh := func() error {
		statements := [][]any{
			{fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, tenant("mailbox_data")), freshID},
			{fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, tenant("mailbox")), freshID},
		}
		body, err := json.Marshal(statements)
		if err != nil {
			return err
		}
		response, err := client.Post(target.String()+"/db/execute?transaction", "application/json", bytes.NewReader(body))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		var result struct {
			Results []struct {
				Error        string `json:"error"`
				RowsAffected int    `json:"rows_affected"`
			} `json:"results"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			return err
		}
		if response.StatusCode != http.StatusOK || len(result.Results) != 2 {
			return fmt.Errorf("unexpected synthetic deletion response")
		}
		for _, row := range result.Results {
			if row.Error != "" || row.RowsAffected != 1 {
				return fmt.Errorf("synthetic deletion did not remove both rows")
			}
		}
		return nil
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.Context().Value(retentionInterceptKey{}) != nil {
			err := deleteFresh()
			mutation <- err
			return err
		}
		return nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "invalid synthetic request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		upper := strings.ToUpper(string(body))
		if armed.Load() {
			observedMu.Lock()
			observed = append(observed, r.URL.Path+" "+string(body))
			observedMu.Unlock()
		}
		selection := armed.Load() && strings.Contains(upper, "RETENTION_RQLITE_RACE_MAILBOX") &&
			strings.Contains(upper, "ORDER BY") && strings.Contains(upper, "CREATED") && strings.Contains(upper, "LIMIT")
		if selection && injected.CompareAndSwap(false, true) {
			if strings.HasSuffix(r.URL.Path, "/db/request") {
				err := deleteFresh()
				mutation <- err
				if err != nil {
					http.Error(w, "synthetic deletion failed", http.StatusBadGateway)
					return
				}
			} else {
				r = r.WithContext(context.WithValue(r.Context(), retentionInterceptKey{}, true))
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	t.Setenv("MP_TEST_DATABASE", server.URL+"?disableClusterDiscovery=true")
	oldID, currentID := retentionFixture(t, "retention_rqlite_race")
	freshID = currentID
	before := DeletedCount()
	armed.Store(true)
	pruneMessages()
	select {
	case err := <-mutation:
		if err != nil {
			t.Fatal(err)
		}
	default:
		observedMu.Lock()
		requests := append([]string(nil), observed...)
		observedMu.Unlock()
		t.Fatalf("the synthetic concurrent deletion did not run; requests: %v", requests)
	}
	for _, item := range []struct {
		id   string
		want int
	}{{oldID, 1}, {freshID, 0}} {
		for _, table := range []string{"mailbox", "mailbox_data"} {
			var count int
			err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant(table)), item.id).Scan(&count)
			if err != nil || count != item.want {
				t.Errorf("concurrent cleanup changed %s: count=%d want=%d error=%v", table, count, item.want, err)
			}
		}
	}
	if got := DeletedCount(); got != before {
		t.Errorf("cleanup counted a stale deletion: before=%d after=%d", before, got)
	}
}
