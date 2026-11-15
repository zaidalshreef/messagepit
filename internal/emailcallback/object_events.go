package emailcallback

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/google/uuid"
)

const objectEventDetails = "Simulated local event; no email was sent."

type objectDeliveryEvent struct {
	RecordType, MessageStream string
	ServerID                  int64
	MessageID, Recipient, Tag string
	DeliveredAt, Details      string
	Metadata                  map[string]string
}

type objectBounceEvent struct {
	RecordType, MessageStream   string
	ID                          uint32
	Type                        string
	TypeCode                    int
	Name, Tag, MessageID        string
	Metadata                    map[string]string
	ServerID                    int64
	Description, Details, Email string
	From, BouncedAt             string
	DumpAvailable, Inactive     bool
	CanActivate                 bool
	Subject                     string
}

type objectEventClient struct {
	Name, Company, Family string
}

type objectEventGeo struct {
	CountryISOCode, Country, RegionISOCode, Region string
	City, Zip, Coords, IP                          string
}

type objectEngagementEvent struct {
	RecordType, MessageStream  string
	Client, OS                 objectEventClient
	Platform, UserAgent        string
	Geo                        objectEventGeo
	MessageID                  string
	Metadata                   map[string]string
	ReceivedAt, Tag, Recipient string
}

type objectOpenEvent struct {
	objectEngagementEvent
	FirstOpen   bool
	ReadSeconds int
}

type objectClickEvent struct {
	objectEngagementEvent
	ClickLocation, OriginalLink string
}

type objectSubscriptionEvent struct {
	RecordType, MessageStream string
	ServerID                  int64
	ChangedAt, Recipient      string
	Origin                    string
	SuppressSending           bool
	MessageID                 *string
	SuppressionReason         *string
	Tag                       *string
	Metadata                  map[string]string
}

func objectEventText(value string, maximum int) bool {
	return len(value) <= maximum && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

// objectEventMessageID unwraps only IDs actually created by the local JSON
// email adapter. A matching suffix on an unrelated capture is not provenance.
func objectEventMessageID(source *storage.EmailEventSource, eventID uuid.UUID) (string, error) {
	id := source.MessageID
	if !objectEventText(id, 2048) {
		return "", inboundemail.ErrInvalid
	}
	if id == "" {
		return eventID.String(), nil
	}
	if source.Metadata.Username == "postmark" {
		if plain, ok := strings.CutSuffix(id, "@devlab.invalid"); ok {
			parsed, err := uuid.Parse(plain)
			if err == nil && parsed.String() == strings.ToLower(plain) {
				return parsed.String(), nil
			}
		}
	}
	return id, nil
}

func objectEventHeaders(source *storage.EmailEventSource) (mail.Header, error) {
	message, err := mail.ReadMessage(io.LimitReader(bytes.NewReader(source.Raw), 1<<20))
	if err != nil || len(message.Header["Message-Id"]) > 1 || strings.Trim(message.Header.Get("Message-ID"), "<>") != source.MessageID {
		return nil, inboundemail.ErrInvalid
	}
	return message.Header, nil
}

func objectBounceFields(headers mail.Header) (string, string, error) {
	if len(headers["From"]) > 1 || len(headers["Subject"]) > 1 {
		return "", "", inboundemail.ErrInvalid
	}
	var from string
	if raw := headers.Get("From"); raw != "" {
		addresses, err := mail.ParseAddressList(raw)
		if err != nil || len(addresses) != 1 {
			return "", "", inboundemail.ErrInvalid
		}
		from = mailaddress.Spec(addresses[0].Address)
		if !objectEventText(from, 2048) {
			return "", "", inboundemail.ErrInvalid
		}
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(headers.Get("Subject"))
	if err != nil || !objectEventText(subject, 8192) {
		return "", "", inboundemail.ErrInvalid
	}
	return from, subject, nil
}

func prepareObjectEmailEvent(source *storage.EmailEventSource, serverID int64, recipient, scenario, linkURL string) (mailevents.PreparedEvent, error) {
	var result mailevents.PreparedEvent
	if linkURL != "" && (scenario != mailevents.ScenarioClick || !mailevents.ValidClickURL(linkURL)) {
		return result, ErrEventSimulationInvalid
	}
	if source == nil || serverID <= 0 || source.Metadata.CaptureMetadataUnavailable || source.Metadata.CaptureTagsUnavailable || len(source.Tags) > 1 || !storage.ValidEmailCaptureTags(source.Tags) || !storage.ValidCaptureMetadata(source.Metadata.CaptureMetadata) {
		return result, inboundemail.ErrInvalid
	}
	stream := source.Metadata.EmailStream
	if stream == "" {
		stream = storage.DefaultEmailStream
	}
	if !storage.ValidEmailStreamID(stream) {
		return result, inboundemail.ErrInvalid
	}
	headers, err := objectEventHeaders(source)
	if err != nil {
		return result, err
	}
	eventID, err := uuid.NewRandom()
	if err != nil {
		return result, err
	}
	messageID, err := objectEventMessageID(source, eventID)
	if err != nil {
		return result, err
	}
	tag := ""
	if len(source.Tags) == 1 {
		tag = source.Tags[0]
	}
	metadata := source.Metadata.CaptureMetadata
	if metadata == nil {
		metadata = map[string]string{}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var body []byte
	switch scenario {
	case mailevents.ScenarioDelivered:
		body, err = json.Marshal(objectDeliveryEvent{
			RecordType: "Delivery", MessageStream: stream, ServerID: serverID, MessageID: messageID,
			Recipient: recipient, Tag: tag, DeliveredAt: now, Details: objectEventDetails, Metadata: metadata,
		})
	case mailevents.ScenarioBounce, mailevents.ScenarioSpamReport:
		from, subject, fieldErr := objectBounceFields(headers)
		if fieldErr != nil {
			return result, fieldErr
		}
		bounceID := binary.BigEndian.Uint32(eventID[:4]) & 0x7fffffff
		if bounceID == 0 {
			bounceID = 1
		}
		bounce := objectBounceEvent{
			RecordType: "Bounce", MessageStream: stream, ID: bounceID, Type: "HardBounce", TypeCode: 1,
			Name: "Hard bounce", Tag: tag, MessageID: messageID, Metadata: metadata, ServerID: serverID,
			Description: "Simulated local bounce; no email was sent.", Details: objectEventDetails, Email: recipient,
			From: from, BouncedAt: now, DumpAvailable: false, Inactive: true, CanActivate: true, Subject: subject,
		}
		if scenario == mailevents.ScenarioSpamReport {
			bounce.RecordType, bounce.Type, bounce.TypeCode = "SpamComplaint", "SpamComplaint", 100001
			bounce.Name, bounce.Description, bounce.CanActivate = "Spam complaint", "Simulated local spam complaint; no email was sent.", false
		}
		body, err = json.Marshal(bounce)
	case mailevents.ScenarioOpen, mailevents.ScenarioClick:
		engagement := objectEngagementEvent{
			MessageStream: stream, Platform: "Unknown", MessageID: messageID,
			Metadata: metadata, ReceivedAt: now, Tag: tag, Recipient: recipient,
		}
		if scenario == mailevents.ScenarioOpen {
			engagement.RecordType = "Open"
			body, err = json.Marshal(objectOpenEvent{objectEngagementEvent: engagement, FirstOpen: true})
		} else {
			engagement.RecordType = "Click"
			if linkURL == "" {
				linkURL = mailevents.DefaultClickURL
			}
			body, err = json.Marshal(objectClickEvent{objectEngagementEvent: engagement, ClickLocation: "HTML", OriginalLink: linkURL})
		}
	case mailevents.ScenarioUnsubscribe, mailevents.ScenarioGroupResubscribe:
		change := objectSubscriptionEvent{
			RecordType: "SubscriptionChange", MessageStream: stream, ServerID: serverID,
			ChangedAt: now, Recipient: recipient, Origin: "Admin", Metadata: map[string]string{},
		}
		if scenario == mailevents.ScenarioUnsubscribe {
			reason := "ManualSuppression"
			change.Origin, change.SuppressSending = "Recipient", true
			change.MessageID, change.Tag, change.SuppressionReason, change.Metadata = &messageID, &tag, &reason, metadata
		}
		body, err = json.Marshal(change)
	default:
		return result, ErrEventSimulationInvalid
	}
	if err != nil {
		return result, err
	}
	if len(body) > 65536 {
		return result, storage.ErrEmailCallbackTooLarge
	}
	return mailevents.PreparedEvent{Format: mailevents.FormatObject, Name: scenario, Body: body}, nil
}

func simulateObjectEmailEvent(ctx context.Context, environmentID, recordID, target, recipient, scenario, linkURL string) (string, error) {
	source, err := storage.ReadEmailEventSource(ctx, environmentID, recordID)
	if err != nil {
		if errors.Is(err, storage.ErrEmailCallbackUnavailable) {
			return "", ErrEventSimulationUnavailable
		}
		return "", err
	}
	serverID, err := storage.EmailClientServerID(ctx, environmentID)
	if err != nil {
		return "", err
	}
	event, err := prepareObjectEmailEvent(source, serverID, recipient, scenario, linkURL)
	if err != nil {
		return "", err
	}
	id, err := storage.QueueSimulatedEmailObjectEvent(ctx, environmentID, recordID, target, recipient, event, source, serverID)
	if errors.Is(err, storage.ErrEmailCallbackQueueFull) || errors.Is(err, storage.ErrEmailCallbackUnavailable) {
		return "", ErrEventSimulationUnavailable
	}
	return id, err
}
