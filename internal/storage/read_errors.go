package storage

import (
	"errors"
	"fmt"

	"github.com/coreydaley/messagepit/internal/logger"
)

// ErrUnreadableCapture indicates that stored capture data could not be decoded.
var ErrUnreadableCapture = errors.New("stored capture could not be read")

func unreadableCapture(kind string) error {
	// Scan and JSON errors can include stored content; do not log or expose them.
	logger.Log().Warnf("[db] unable to decode stored %s capture", kind)
	return fmt.Errorf("%s: %w", kind, ErrUnreadableCapture)
}
