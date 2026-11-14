// Package stats stores and returns MessagePit statistics
package stats

import (
	"runtime"
	"sync"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
)

var (
	// StartedAt is set to the current time when MessagePit starts
	startedAt time.Time

	// Runtime counters are protected during concurrent updates.
	runtimeMu sync.RWMutex

	smtpAccepted     uint64
	smtpAcceptedSize uint64
	smtpRejected     uint64
	smtpIgnored      uint64
)

// AppInformation struct
// swagger:model AppInformation
type AppInformation struct {
	// Current MIM DevLab version
	Version string
	// LatestVersion is disabled in the MIM DevLab information API.
	LatestVersion string
	// Database path
	Database string
	// Database size in bytes
	DatabaseSize uint64
	// Total number of messages in the database
	Messages uint64
	// Total number of messages in the database
	Unread uint64
	// Tags and message totals per tag
	Tags map[string]int64
	// Runtime statistics
	RuntimeStats struct {
		// MIM DevLab server uptime in seconds
		Uptime uint64
		// Current memory usage in bytes
		Memory uint64
		// Database runtime messages deleted
		MessagesDeleted uint64
		// Accepted runtime SMTP messages
		SMTPAccepted uint64
		// Total runtime accepted messages size in bytes
		SMTPAcceptedSize uint64
		// Rejected runtime SMTP messages
		SMTPRejected uint64
		// Ignored runtime SMTP messages (when using --ignore-duplicate-ids)
		SMTPIgnored uint64
	}
}

// Load the current statistics
func Load(_ bool) AppInformation {
	info := AppInformation{Version: config.Version, LatestVersion: "disabled"}

	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	info.RuntimeStats.Memory = m.Sys - m.HeapReleased
	runtimeMu.RLock()
	start := startedAt
	info.RuntimeStats.SMTPAccepted = smtpAccepted
	info.RuntimeStats.SMTPAcceptedSize = smtpAcceptedSize
	info.RuntimeStats.SMTPRejected = smtpRejected
	info.RuntimeStats.SMTPIgnored = smtpIgnored
	runtimeMu.RUnlock()
	if !start.IsZero() {
		info.RuntimeStats.Uptime = uint64(time.Since(start).Seconds())
	}
	info.RuntimeStats.MessagesDeleted = storage.DeletedCount()

	info.Database = config.Database
	info.DatabaseSize = storage.DbSize()
	info.Messages = storage.CountTotal()
	info.Unread = storage.CountUnread()
	info.Tags = storage.GetAllTagsCount()

	return info
}

// Track will start the statistics logging in memory
func Track() {
	runtimeMu.Lock()
	startedAt = time.Now()
	runtimeMu.Unlock()
}

// LogSMTPAccepted logs a successful SMTP transaction
func LogSMTPAccepted(size int) {
	runtimeMu.Lock()
	smtpAccepted = smtpAccepted + 1
	smtpAcceptedSize = smtpAcceptedSize + tools.SafeUint64(size)
	runtimeMu.Unlock()
}

// LogSMTPRejected logs a rejected SMTP transaction
func LogSMTPRejected() {
	runtimeMu.Lock()
	smtpRejected = smtpRejected + 1
	runtimeMu.Unlock()
}

// LogSMTPIgnored logs an ignored SMTP transaction
func LogSMTPIgnored() {
	runtimeMu.Lock()
	smtpIgnored = smtpIgnored + 1
	runtimeMu.Unlock()
}
