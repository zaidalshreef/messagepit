package mailgun

import (
	"net/http"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMultipartDecodedNameBaseline(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			fields := []testField{textField("from", "=?UTF-8?Q?Bad=00name?= <sender@example.test>"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Synthetic")}
			w := h.request(fields, h.env, h.writer)
			if w.Code != http.StatusBadRequest {
				t.Errorf("encoded invalid sender returned %d", w.Code)
			}
			if storage.CountTotal() != 0 {
				t.Error("encoded invalid sender created a capture")
			}
		})
	}
}
