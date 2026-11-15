package storage

import (
	"net/mail"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/coreydaley/messagepit/internal/html2text"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/jhillyerd/enmime/v2"
)

var (
	// for stats to prevent import cycle
	mu sync.RWMutex
	// StatsDeleted is maintained under mu; use DeletedCount for concurrent reads.
	StatsDeleted uint64
)

// AddTempFile adds a file to the slice of files to delete on exit
func AddTempFile(s string) {
	temporaryFiles = append(temporaryFiles, s)
}

// DeleteTempFiles will delete files added via AddTempFiles
func deleteTempFiles() {
	for _, f := range temporaryFiles {
		if err := os.Remove(f); err == nil {
			logger.Log().Debugf("removed temporary file: %s", f)
		}
	}
}

// Destination fields may occur more than once in older message formats.
// Parse each occurrence separately to preserve the parser's encoded-name handling.
func addressToSlice(env *enmime.Envelope, key string) []*mail.Address {
	if env.Root != nil && (key == "To" || key == "Cc" || key == "Bcc") {
		addresses := []*mail.Address{}
		for _, value := range env.Root.Header.Values(key) {
			if parsed, err := enmime.ParseAddressList(value); err == nil {
				addresses = append(addresses, parsed...)
			}
		}
		return addresses
	}
	data, err := env.AddressList(key)
	if err != nil || data == nil {
		return []*mail.Address{}
	}

	return data
}

// Generate the search text from headers, both body alternatives and attachment names.
func createSearchText(env *enmime.Envelope, metadata Metadata) string {
	var b strings.Builder

	b.WriteString(env.GetHeader("From") + " ")
	b.WriteString(env.GetHeader("Subject") + " ")
	for _, name := range []string{"To", "Cc", "Bcc"} {
		b.WriteString(strings.Join(env.GetHeaderValues(name), " ") + " ")
	}
	if metadata.BccFromEnvelope {
		for _, recipient := range metadata.Bcc {
			if recipient != nil {
				b.WriteString(recipient.Name + " " + recipient.Address + " ")
			}
		}
	}
	b.WriteString(env.GetHeader("Reply-To") + " ")
	b.WriteString(env.GetHeader("Return-Path") + " ")
	b.WriteString(metadata.EmailStream + " ")
	keys := make([]string, 0, len(metadata.CaptureMetadata))
	for key := range metadata.CaptureMetadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		b.WriteString(key + " " + metadata.CaptureMetadata[key] + " ")
	}

	h := html2text.Strip(env.HTML, true)
	if h != "" {
		b.WriteString(h + " ")
	}
	if env.Text != "" && env.Text != h {
		b.WriteString(env.Text + " ")
	}
	// add attachment filenames
	for _, a := range env.Attachments {
		b.WriteString(a.FileName + " ")
	}

	d := cleanString(b.String())

	return d
}

// CleanString removes unwanted characters from stored search text and search queries
func cleanString(str string) string {
	return strings.ToLower(cleanStringPreserveCase(str))
}

// cleanStringPreserveCase retains non-ASCII case for SQLite LIKE filters.
func cleanStringPreserveCase(str string) string {
	// replace \uFEFF with space, see https://github.com/golang/go/issues/42274#issuecomment-1017258184
	str = strings.ReplaceAll(str, string('\uFEFF'), " ")

	// remove/replace new lines
	re := regexp.MustCompile(`(\r?\n|\t|>|<|"|\,|;|\(|\))`)
	str = re.ReplaceAllString(str, " ")

	// remove duplicate whitespace and trim
	return strings.Join(strings.Fields(strings.TrimSpace(str)), " ")
}

// LogMessagesDeleted logs the number of messages deleted
func logMessagesDeleted(n int) {
	mu.Lock()
	StatsDeleted = StatsDeleted + tools.SafeUint64(n)
	mu.Unlock()
}

// DeletedCount returns the process-local number of deleted email messages.
func DeletedCount() uint64 {
	mu.RLock()
	defer mu.RUnlock()
	return StatsDeleted
}

// IsFile returns whether a path is a file
func isFile(path string) bool {
	info, err := os.Stat(path)
	if os.IsNotExist(err) || !info.Mode().IsRegular() {
		return false
	}

	return true
}

// Convert `%` to `%%` for SQL searches
func escPercentChar(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}
