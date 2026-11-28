package storage

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// Database cron runs every minute
func dbCron(ctx context.Context) {
	if config.DisableAutoVACUUM {
		if sqlDriver == "rqlite" {
			logger.Log().Warn("[db] disable-auto-vacuum has no effect as rqlite handles vacuuming automatically")
		} else {
			logger.Log().Infof("[db] auto-VACUUM is disabled")
		}
	}

	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		currentTime := time.Now()
		sinceLastDbAction := currentTime.Sub(time.Unix(0, dbLastAction.Load()))

		// only run the database has been idle for 5 minutes
		if math.Floor(sinceLastDbAction.Minutes()) == 5 {
			deletedSize := getDeletedSize()

			if deletedSize > 0 {
				total := totalMessagesSize()
				var deletedPercent float64
				if total == 0 {
					deletedPercent = 100
				} else {
					deletedPercent = float64(deletedSize * 100 / total)
				}
				// only vacuum the DB if at least 1% of mail storage size has been deleted
				if !config.DisableAutoVACUUM && deletedPercent >= 1 {
					logger.Log().Debugf("[db] deleted messages is %f%% of total size, reclaim space", deletedPercent)
					vacuumDb()
				}
			}
		}

		pruneMessages()
		if config.WorkspaceEnabled() {
			if err := PruneEnvironmentRecords(ctx, currentTime); err != nil {
				logger.Log().Errorf("[db] environment retention failed: %s", err)
			}
			if err := PruneCorrelationObservations(ctx, currentTime); err != nil {
				logger.Log().Errorf("[db] observation cleanup failed: %s", err)
			}
		}
	}
}

// automaticEmailSelection builds a bounded selection to execute inside the
// same transaction as deletion, including the count used by --max.
func automaticEmailSelection(now time.Time) (string, []any) {
	var selections []string
	var args []any
	mailbox := tenant("mailbox")
	if config.MaxMessages > 0 {
		offset := config.MaxMessages
		if config.DemoMode {
			offset = 500
		}
		selection := fmt.Sprintf(`SELECT m.ID FROM %s m WHERE (SELECT COUNT(*) FROM %s) > ?`, mailbox, mailbox)
		args = append(args, config.MaxMessages)
		countEligible := fmt.Sprintf(`SELECT COUNT(*) FROM %s c`, mailbox)
		if config.WorkspaceEnabled() {
			selection += ` AND ` + ownershipPredicate("m.ID")
			args = append(args, "email", LegacyEnvironmentID, LegacyEnvironmentID)
			countEligible += ` WHERE ` + ownershipPredicate("c.ID")
			args = append(args, "email", LegacyEnvironmentID, LegacyEnvironmentID)
		}
		selection += ` ORDER BY m.Created ASC, m.ID ASC LIMIT MIN(5000, MAX(0, (` + countEligible + `) - ?))`
		args = append(args, offset)
		selections = append(selections, `SELECT ID FROM (`+selection+`)`)
	}
	if config.MaxAgeInHours > 0 {
		cutoff := now.Add(time.Duration(-config.MaxAgeInHours) * time.Hour).UnixMilli()
		selection := fmt.Sprintf(`SELECT m.ID FROM %s m WHERE m.Created < ?`, mailbox)
		args = append(args, cutoff)
		if config.WorkspaceEnabled() {
			selection += ` AND ` + ownershipPredicate("m.ID")
			args = append(args, "email", LegacyEnvironmentID, LegacyEnvironmentID)
		}
		selection += ` LIMIT 5000`
		selections = append(selections, `SELECT ID FROM (`+selection+`)`)
	}
	return strings.Join(selections, ` UNION `), args
}

// pruneMessages deletes emails selected by the configured count and age limits.
func pruneMessages() {
	start := time.Now()
	selection, args := automaticEmailSelection(start)
	if selection == "" {
		return
	}

	var deleted []string
	var prunedSize uint64
	var err error
	if sqlDriver == "rqlite" {
		// Defer (skip) IDs pinned by an active POP3 maildrop lease; do not fail the prune.
		deleted, prunedSize, err = deleteRqliteSelectedMessages(context.Background(), selection, args, 0, pinSkip)
	} else {
		// Defer (skip) IDs pinned by an active POP3 maildrop lease; do not fail the prune.
		deleted, prunedSize, err = deleteSQLiteMessagesMatchingWithPolicy(`m.ID IN (`+selection+`)`, args, pinSkip, "")
	}
	if err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
		return
	}
	if len(deleted) == 0 {
		return
	}

	addDeletedSize(prunedSize)
	markDatabaseAction()

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] auto-pruned %d messages in %s", len(deleted), elapsed)

	logMessagesDeleted(len(deleted))

	if config.DemoMode {
		vacuumDb()
	}

	broadcast("prune", nil)
	if config.WorkspaceEnabled() {
		scopedevents.Notify(LegacyEnvironmentID)
	}
}

// Vacuum the database to reclaim space from deleted messages
func vacuumDb() {
	if sqlDriver == "rqlite" {
		// let rqlite handle vacuuming
		return
	}

	start := time.Now()

	// set WAL file checkpoint
	if _, err := db.Exec("PRAGMA wal_checkpoint"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
		return
	}

	// vacuum database
	if _, err := db.Exec("VACUUM"); err != nil {
		logger.Log().Errorf("[db] VACUUM: %s", err.Error())
		return
	}

	// truncate WAL file
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
		return
	}

	if err := SettingPut("DeletedSize", "0"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] vacuum completed in %s", elapsed)
}
