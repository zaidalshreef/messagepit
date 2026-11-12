package stats

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRuntimeStatsCanBeReadDuringCaptureAndDeletion(t *testing.T) {
	oldDB, oldTenant, oldLogging := config.Database, config.TenantID, logger.NoLogging
	t.Cleanup(func() { config.Database, config.TenantID, logger.NoLogging = oldDB, oldTenant, oldLogging })
	config.Database, config.TenantID, logger.NoLogging = filepath.Join(t.TempDir(), "stats.db"), "", true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	start := make(chan struct{})
	errors := make(chan error, 1)
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		for range 25 {
			Track()
			LogSMTPAccepted(7)
			LogSMTPRejected()
			LogSMTPIgnored()
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
			if _, err := storage.Store(&message, nil); err != nil {
				errors <- err
				return
			}
			if err := storage.DeleteAllMessages(); err != nil {
				errors <- err
				return
			}
		}
	}()
	go func() {
		defer workers.Done()
		<-start
		for range 200 {
			_ = Load(false)
		}
	}()
	close(start)
	workers.Wait()
	select {
	case err := <-errors:
		t.Fatal(err)
	default:
	}
}
