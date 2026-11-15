package sendgrid

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/mailadapter"
)

func scheduleTimes(msg *mailSendRequest, now time.Time) ([]time.Time, bool, error) {
	if len(msg.SendEachAt) != 0 {
		return nil, false, errors.New("send_each_at is not supported")
	}
	root, hasSchedule, err := mailadapter.ParseUnixSchedule(msg.SendAt, now)
	if err != nil {
		return nil, false, err
	}
	due := make([]time.Time, len(msg.Personalizations))
	for i, item := range msg.Personalizations {
		if len(item.SendEachAt) != 0 {
			return nil, false, fmt.Errorf("personalizations[%d].send_each_at is not supported", i)
		}
		value, present, err := mailadapter.ParseUnixSchedule(item.SendAt, now)
		if err != nil {
			return nil, false, fmt.Errorf("personalizations[%d].%w", i, err)
		}
		due[i] = root
		if present {
			due[i], hasSchedule = value, true
		}
	}
	return due, hasSchedule, nil
}

func scheduledBatchID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var id string
	if json.Unmarshal(raw, &id) != nil || id == "" || len(id) > 128 {
		return "", errors.New("batch_id is invalid or unavailable")
	}
	return id, nil
}
