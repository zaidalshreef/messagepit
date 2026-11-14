package sendgrid

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func parseSendAt(value json.RawMessage, now time.Time) (time.Time, bool, error) {
	if len(value) == 0 {
		return time.Time{}, false, nil
	}
	var seconds int64
	if string(value) == "null" || json.Unmarshal(value, &seconds) != nil || seconds > now.Add(72*time.Hour).Unix() {
		return time.Time{}, true, errors.New("send_at must be an integer timestamp within 72 hours")
	}
	if seconds <= now.Unix() {
		return time.Time{}, true, nil
	}
	return time.Unix(seconds, 0).UTC(), true, nil
}

func scheduleTimes(msg *mailSendRequest, now time.Time) ([]time.Time, bool, error) {
	if len(msg.SendEachAt) != 0 || len(msg.BatchID) != 0 {
		return nil, false, errors.New("send_each_at and batch_id are not supported")
	}
	root, hasSchedule, err := parseSendAt(msg.SendAt, now)
	if err != nil {
		return nil, false, err
	}
	due := make([]time.Time, len(msg.Personalizations))
	for i, item := range msg.Personalizations {
		if len(item.SendEachAt) != 0 {
			return nil, false, fmt.Errorf("personalizations[%d].send_each_at is not supported", i)
		}
		value, present, err := parseSendAt(item.SendAt, now)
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
