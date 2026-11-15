package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/coreydaley/messagepit/internal/qa"
)

var ErrSMSQueueSettingsChanged = errors.New("SMS queue settings changed")

// smsQueueData stays on the capture after callback work is compacted.
type smsQueueData struct {
	ValiditySeconds  int    `json:"validity_seconds"`
	HoldMilliseconds int64  `json:"hold_ms"`
	EnteredAt        int64  `json:"entered_at"`
	Deadline         int64  `json:"deadline"`
	ReadyAt          int64  `json:"ready_at"`
	ResolvedAt       int64  `json:"resolved_at"`
	Outcome          string `json:"outcome"`
}

func initialSMSQueue(options *SMSQueueOptions) (string, error) {
	if options == nil || options.ValiditySeconds < 1 || options.ValiditySeconds > MaxSMSQueueSeconds || options.HoldMilliseconds < 0 || options.HoldMilliseconds > int64(MaxSMSQueueSeconds)*1000 {
		return "", ErrInvalidScheduledSMS
	}
	encoded, err := json.Marshal(smsQueueData{ValiditySeconds: options.ValiditySeconds, HoldMilliseconds: options.HoldMilliseconds})
	return string(encoded), err
}

func smsQueueView(encoded, direction string, schedule *SMSSchedule) (*SMSQueue, error) {
	if encoded == "" {
		return nil, nil
	}
	var state smsQueueData
	var fields map[string]json.RawMessage
	if len(encoded) > 1024 || qa.ValidateStrictJSON(context.Background(), []byte(encoded), 1024) != nil || json.Unmarshal([]byte(encoded), &fields) != nil || len(fields) != 7 || len(fields["validity_seconds"]) == 0 || len(fields["hold_ms"]) == 0 || len(fields["entered_at"]) == 0 || len(fields["deadline"]) == 0 || len(fields["ready_at"]) == 0 || len(fields["resolved_at"]) == 0 || len(fields["outcome"]) == 0 || json.Unmarshal([]byte(encoded), &state) != nil || direction != "outbound" || state.ValiditySeconds < 1 || state.ValiditySeconds > MaxSMSQueueSeconds || state.HoldMilliseconds < 0 || state.HoldMilliseconds > int64(MaxSMSQueueSeconds)*1000 || state.EnteredAt < 0 || state.Deadline < 0 || state.ReadyAt < 0 || state.ResolvedAt < 0 {
		return nil, unreadableCapture("SMS")
	}
	for _, field := range fields {
		if string(field) == "null" {
			return nil, unreadableCapture("SMS")
		}
	}
	queue := &SMSQueue{ValiditySeconds: state.ValiditySeconds, State: "pending", readyAt: state.ReadyAt}
	if state.EnteredAt == 0 {
		if schedule == nil || schedule.State == "released" || state.Deadline != 0 || state.ReadyAt != 0 || state.ResolvedAt != 0 || state.Outcome != "" {
			return nil, unreadableCapture("SMS")
		}
		switch schedule.State {
		case "canceled":
			queue.State = "canceled"
		case "failed":
			queue.State = "stopped"
		}
		return queue, nil
	}
	if schedule != nil && schedule.State != "released" || state.EnteredAt > math.MaxInt64-int64(state.ValiditySeconds)*1000 || state.EnteredAt > math.MaxInt64-state.HoldMilliseconds || state.Deadline != state.EnteredAt+int64(state.ValiditySeconds)*1000 || state.ReadyAt != state.EnteredAt+state.HoldMilliseconds {
		return nil, unreadableCapture("SMS")
	}
	entered, deadline := time.UnixMilli(state.EnteredAt).UTC(), time.UnixMilli(state.Deadline).UTC()
	queue.EnteredAt, queue.Deadline = &entered, &deadline
	if state.ResolvedAt == 0 {
		if state.Outcome != "" {
			return nil, unreadableCapture("SMS")
		}
		queue.State = "queued"
		return queue, nil
	}
	if state.Outcome == "expired" && state.ResolvedAt >= state.Deadline {
		queue.State, queue.ErrorCode = "expired", 30036
	} else if state.Outcome == "handed_off" && state.ResolvedAt >= state.ReadyAt && state.ResolvedAt < state.Deadline {
		queue.State = "handed_off"
	} else {
		return nil, unreadableCapture("SMS")
	}
	resolved := time.UnixMilli(state.ResolvedAt).UTC()
	queue.ResolvedAt = &resolved
	return queue, nil
}

func checkSMSQueueSettingsSnapshot(ctx context.Context, execer recordExecer, environmentID string, options *SMSQueueOptions) error {
	if options == nil || !options.CheckSettings {
		return nil
	}
	key, err := smsQueueSettingsKey(environmentID)
	if err != nil {
		return err
	}
	var current string
	err = execer.QueryRowContext(ctx, `SELECT Value FROM `+tenant("settings")+` WHERE Key = ?`, key).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) && !options.SettingsPresent {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) || !options.SettingsPresent || current != options.SettingsValue {
		return ErrSMSQueueSettingsChanged
	}
	return nil
}
