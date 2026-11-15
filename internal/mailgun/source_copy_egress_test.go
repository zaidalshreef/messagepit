package mailgun

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSourceCopyDoesNotTriggerConfiguredEgress(t *testing.T) {
	h := newTemplateHarness(t, "standalone")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatal("source capture failed")
	}
	page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false))
	key := page.Items[0].Storage.Key
	var callbacks atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callbacks.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	connected := make(chan struct{}, 1)
	go func() {
		connection, err := listener.Accept()
		if err == nil {
			connected <- struct{}{}
			_ = connection.Close()
		}
	}()
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	oldHook, oldWebhook, oldEvents := storage.WebhookFunc, config.WebhookURL, config.EmailWebhookURL
	oldRelayAll, oldRelay, oldForward := config.SMTPRelayAll, config.SMTPRelayConfig, config.SMTPForwardConfig
	t.Cleanup(func() {
		storage.WebhookFunc, config.WebhookURL, config.EmailWebhookURL = oldHook, oldWebhook, oldEvents
		config.SMTPRelayAll, config.SMTPRelayConfig, config.SMTPForwardConfig = oldRelayAll, oldRelay, oldForward
	})
	storage.WebhookFunc = func(any) { callbacks.Add(1) }
	config.WebhookURL, config.EmailWebhookURL = receiver.URL, receiver.URL
	config.SMTPRelayAll = true
	config.SMTPRelayConfig.Host, config.SMTPRelayConfig.Port = host, port
	config.SMTPForwardConfig.Host, config.SMTPForwardConfig.Port = host, port
	w := sourceCopyRequest(t, h, "example.test", key, []testField{textField("to", "two@example.test")}, h.writer, h.env)
	if w.Code != http.StatusOK {
		t.Fatalf("copy returned %d", w.Code)
	}
	select {
	case <-connected:
		t.Fatal("local copy opened an SMTP connection")
	case <-time.After(250 * time.Millisecond):
	}
	if callbacks.Load() != 0 {
		t.Fatal("local copy triggered a configured callback")
	}
}
