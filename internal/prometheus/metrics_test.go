package prometheus

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/smtp"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/smtpd"
	"github.com/coreydaley/messagepit/internal/stats"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMetricsCountEventsOnceAcrossUpdates(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldLogging := config.Database, config.TenantID, config.LocalAuth, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, logger.NoLogging = oldDB, oldTenant, oldLocal, oldLogging
	})
	config.Database, config.TenantID, config.LocalAuth, logger.NoLogging = filepath.Join(t.TempDir(), "metrics.db"), "", false, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &smtpd.Server{MsgIDHandler: smtpd.SaveToDatabase, Hostname: "localhost", AppName: "metrics-test", DisableReverseDNS: true, Timeout: 5 * time.Second}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	defer func() {
		_ = server.Close()
		_ = listener.Close()
		<-stopped
	}()
	sendAndDeleteEmail := func() uint64 {
		t.Helper()
		message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMessage-ID: <synthetic@example.test>\r\nSubject: Synthetic\r\n\r\nSynthetic body\r\n")
		if err := smtp.SendMail(listener.Addr().String(), nil, "sender@example.test", []string{"recipient@example.test"}, message); err != nil {
			t.Fatal(err)
		}
		messages, err := storage.List(0, 0, 10)
		if err != nil || len(messages) != 1 {
			t.Fatalf("captured email: count=%d error=%v", len(messages), err)
		}
		size := messages[0].Size
		if err := storage.DeleteAllMessages(); err != nil {
			t.Fatal(err)
		}
		return size
	}
	firstSize := sendAndDeleteEmail()
	stats.LogSMTPRejected()
	stats.LogSMTPIgnored()
	initMetrics()
	updateMetrics()

	scrape := func() map[string]float64 {
		t.Helper()
		w := httptest.NewRecorder()
		GetHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("metrics returned %d", w.Code)
		}
		values := map[string]float64{}
		scanner := bufio.NewScanner(strings.NewReader(w.Body.String()))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) != 2 || strings.HasPrefix(fields[0], "#") {
				continue
			}
			value, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				t.Fatalf("invalid metric value: %v", err)
			}
			values[fields[0]] = value
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"messagepit_messages_deleted_total", "messagepit_smtp_accepted_total", "messagepit_smtp_rejected_total", "messagepit_smtp_ignored_total", "messagepit_smtp_accepted_size_bytes_total"} {
			if !strings.Contains(w.Body.String(), "# TYPE "+name+" counter\n") {
				t.Errorf("%s is missing its counter type", name)
			}
		}
		return values
	}
	check := func(stage string, want map[string]float64) {
		t.Helper()
		values := scrape()
		for name, expected := range want {
			if got, ok := values[name]; !ok || got != expected {
				t.Errorf("%s: %s = %v (present=%v), want %v", stage, name, got, ok, expected)
			}
		}
	}
	want := map[string]float64{
		"messagepit_messages_deleted_total": 1, "messagepit_smtp_accepted_total": 1,
		"messagepit_smtp_rejected_total": 1, "messagepit_smtp_ignored_total": 1,
		"messagepit_smtp_accepted_size_bytes_total": float64(firstSize),
	}
	check("initial", want)
	if uptime := scrape()["messagepit_uptime_seconds"]; uptime > 60 {
		t.Errorf("uptime before HTTP listener startup = %v seconds", uptime)
	}
	updateMetrics()
	check("idle refresh", want)
	var refreshes sync.WaitGroup
	for range 8 {
		refreshes.Add(1)
		go func() { defer refreshes.Done(); updateMetrics() }()
	}
	refreshes.Wait()
	check("concurrent idle refresh", want)
	secondSize := sendAndDeleteEmail()
	stats.LogSMTPRejected()
	stats.LogSMTPIgnored()
	updateMetrics()
	check("new events", map[string]float64{
		"messagepit_messages_deleted_total": 2, "messagepit_smtp_accepted_total": 2,
		"messagepit_smtp_rejected_total": 2, "messagepit_smtp_ignored_total": 2,
		"messagepit_smtp_accepted_size_bytes_total": float64(firstSize + secondSize),
	})
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Metrics")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Scoped")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	env := envs[0].ID
	storeScopedEmail := func() string {
		t.Helper()
		message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scoped\r\n\r\nSynthetic body\r\n")
		id, err := storage.StoreInEnvironment(ctx, env, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	emailID := storeScopedEmail()
	smsID, err := storage.StoreSMSInEnvironment(ctx, env, "sender", "recipient", "Synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteEnvironmentRecord(ctx, "email", emailID, env); err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteEnvironmentRecord(ctx, "sms", smsID, env); err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteEnvironmentRecord(ctx, "email", emailID, env); err == nil {
		t.Fatal("deleting an already removed email succeeded")
	}
	updateMetrics()
	check("scoped deletion", map[string]float64{"messagepit_messages_deleted_total": 3})
	if err := storage.SetEnvironmentRetention(ctx, env, 3600); err != nil {
		t.Fatal(err)
	}
	emailID = storeScopedEmail()
	smsID, err = storage.StoreSMSInEnvironment(ctx, env, "sender", "recipient", "Synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.PruneEnvironmentRecords(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, record := range []struct{ kind, id string }{{"email", emailID}, {"sms", smsID}} {
		if exists, err := storage.RecordInEnvironment(ctx, record.kind, record.id, env); err != nil || exists {
			t.Fatalf("retention left a %s record: %v", record.kind, err)
		}
	}
	updateMetrics()
	check("scoped retention", map[string]float64{"messagepit_messages_deleted_total": 4})
	const extra = 50
	start := make(chan struct{})
	var concurrent sync.WaitGroup
	concurrent.Add(2)
	go func() {
		defer concurrent.Done()
		<-start
		for range extra {
			stats.LogSMTPAccepted(7)
			stats.LogSMTPRejected()
			stats.LogSMTPIgnored()
			runtime.Gosched()
		}
	}()
	go func() {
		defer concurrent.Done()
		<-start
		for range extra {
			updateMetrics()
		}
	}()
	close(start)
	concurrent.Wait()
	updateMetrics()
	check("concurrent events and refreshes", map[string]float64{
		"messagepit_messages_deleted_total": 4, "messagepit_smtp_accepted_total": 2 + extra,
		"messagepit_smtp_rejected_total": 2 + extra, "messagepit_smtp_ignored_total": 2 + extra,
		"messagepit_smtp_accepted_size_bytes_total": float64(firstSize + secondSize + 7*extra),
	})
}
