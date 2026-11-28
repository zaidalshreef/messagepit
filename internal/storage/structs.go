package storage

import (
	"net/mail"
	"time"
)

// Message data excluding physical attachments
//
// swagger:model Message
type Message struct {
	// Database ID
	ID string
	// Message ID
	MessageID string
	// From address
	From *mail.Address
	// To addresses
	To []*mail.Address
	// Cc addresses
	Cc []*mail.Address
	// Bcc addresses
	Bcc []*mail.Address
	// ReplyTo addresses
	ReplyTo []*mail.Address
	// Return-Path
	ReturnPath string
	// Message subject
	Subject string
	// List-Unsubscribe header information
	ListUnsubscribe ListUnsubscribe
	// Message RFC3339Nano date & time (if set), else date & time received
	// ([extended RFC3339](https://tools.ietf.org/html/rfc3339#section-5.6) format with optional nano seconds)
	Date time.Time
	// CapturedAt is the local capture time, when known. Historical records may lack it.
	CapturedAt *time.Time `json:"-"`
	// Message tags
	Tags []string
	// CaptureTagsUnavailable indicates that application-supplied tags could not be represented.
	CaptureTagsUnavailable bool `json:",omitempty"`
	// Username used for authentication (if provided) with the SMTP or Send API
	Username string
	// SourceDomain identifies the declared capture domain, when known.
	SourceDomain string `json:",omitempty"`
	// LocalCopyRecipients is the new envelope of a manually captured copy.
	LocalCopyRecipients []string `json:",omitempty"`
	// Application-supplied capture metadata, when present.
	CaptureMetadata map[string]string `json:",omitempty"`
	// EmailStream identifies a configured local outgoing stream, when known.
	EmailStream string `json:",omitempty"`
	// CaptureMetadataUnavailable indicates that metadata could not be represented in the shared view.
	CaptureMetadataUnavailable bool `json:",omitempty"`
	// Tracking records application-requested tracking settings, not actual engagement.
	Tracking *EmailTracking `json:",omitempty"`
	// TrackingUnavailable indicates ambiguous or unsupported requested settings.
	TrackingUnavailable bool `json:",omitempty"`
	// DeliverySecurity records requested settings, not a transport outcome.
	DeliverySecurity *EmailDeliverySecurity `json:",omitempty"`
	// DeliverySecurityUnavailable indicates ambiguous or unrepresentable requests.
	DeliverySecurityUnavailable bool `json:",omitempty"`
	// Message body text
	Text string
	// TextIsGenerated indicates that the parser generated Text from HTML.
	// Scoped API responses expose it separately; legacy message JSON stays unchanged.
	TextIsGenerated bool `json:"-"`
	// Message body HTML
	HTML string
	// AMPSource is the decoded AMP alternative, when it can be inspected safely.
	AMPSource *string `json:",omitempty"`
	// AMPSourceUnavailable indicates that the AMP alternative could not be inspected.
	AMPSourceUnavailable bool `json:",omitempty"`
	// Message size in bytes
	Size uint64
	// Inline message attachments
	Inline []Attachment
	// Message attachments
	Attachments []Attachment
}

// Attachment struct for inline images and attachments
//
// swagger:model Attachment
type Attachment struct {
	// Attachment part ID
	PartID string
	// File name
	FileName string
	// Content type
	ContentType string
	// Content ID
	ContentID string
	// Size in bytes
	Size uint64
	// File checksums
	Checksums struct {
		// MD5 checksum hash of file
		MD5 string
		// SHA1 checksum hash of file
		SHA1 string
		// SHA256 checksum hash of file
		SHA256 string
	}
}

// MessageSummary struct for frontend messages
//
// swagger:model MessageSummary
type MessageSummary struct {
	// Database ID
	ID string
	// Message ID
	MessageID string
	// Read status
	Read bool
	// From address
	From *mail.Address
	// To address
	To []*mail.Address
	// Cc addresses
	Cc []*mail.Address
	// Bcc addresses
	Bcc []*mail.Address
	// Reply-To address
	ReplyTo []*mail.Address
	// Email subject
	Subject string
	// Received RFC3339Nano date & time ([extended RFC3339](https://tools.ietf.org/html/rfc3339#section-5.6) format with optional nano seconds)
	Created time.Time
	// Username used for authentication (if provided) with the SMTP or Send API
	Username string
	// Message tags
	Tags []string
	// Message size in bytes (total)
	Size uint64
	// Whether the message has any attachments
	Attachments int
	// Message snippet includes up to 250 characters
	Snippet string
}

// MailboxStats struct for quick mailbox total/read lookups
type MailboxStats struct {
	Total  uint64
	Unread uint64
	Tags   []string
}

// SMSMessage represents a stored SMS message
//
// swagger:model SMSMessage
type SMSMessage struct {
	// Database ID
	ID string
	// Sender phone number
	From string
	// Recipient phone number
	To string
	// Message body
	Body string
	// OriginalSegments retains the estimated segment count after body redaction.
	OriginalSegments int `json:"-"`
	// Feedback is a local report of a recipient action, not delivery proof.
	Feedback string `json:",omitempty"`
	// FeedbackConfirmedAt stores the first confirmation time, or the opt-in sentinel.
	FeedbackConfirmedAt int64 `json:"-"`
	// Direction distinguishes captured outgoing messages from simulated incoming messages.
	Direction string
	// Captured media URLs; the files are not downloaded.
	MediaURLs []string `json:",omitempty"`
	// MediaOrdinals retain the original reference positions for stable local IDs.
	MediaOrdinals []int `json:"-"`
	// Stored values allow a deletion to compare the exact snapshot it inspected.
	mediaSnapshotID, mediaURLsSnapshot, mediaTypesSnapshot, mediaOrdinalsSnapshot string
	mediaSnapshotValid                                                            bool
	// ForcedMMS records the application's requested local MMS simulation.
	ForcedMMS bool `json:",omitempty"`
	// DeclaredMediaContentTypes are user declarations aligned with MediaURLs, not verified file types.
	DeclaredMediaContentTypes []string `json:",omitempty"`
	// Account identifier supplied by the client
	AccountSID string
	// Messaging service identifier, if supplied; an empty From was not selected locally.
	MessagingServiceSID string `json:",omitempty"`
	// Schedule describes a locally simulated scheduled resource, when present.
	Schedule *SMSSchedule `json:",omitempty"`
	// Queue describes a locally simulated outgoing queue when validity is enabled.
	Queue *SMSQueue `json:",omitempty"`
	// QueueOptions are transient create-time settings, never an API response.
	QueueOptions *SMSQueueOptions `json:"-"`
	// Scheduled timestamps are private millisecond timestamps for local simulation.
	ScheduledAt int64 `json:"-"`
	CanceledAt  int64 `json:"-"`
	ReleasedAt  int64 `json:"-"`
	StoppedAt   int64 `json:"-"`
	// Read status
	Read bool
	// Received date & time
	Created time.Time
}

// SMSMessageSummary is used for list views and websocket broadcasts
//
// swagger:model SMSMessageSummary
type SMSMessageSummary struct {
	// Database ID
	ID string
	// Sender phone number
	From string
	// Recipient phone number
	To string
	// Message body (full — SMS messages are short)
	Body string
	// Direction distinguishes captured outgoing messages from simulated incoming messages.
	Direction string
	// Number of captured media URLs.
	MediaCount int `json:",omitempty"`
	// ForcedMMS records the application's requested local MMS simulation.
	ForcedMMS bool `json:",omitempty"`
	// Messaging service identifier, if supplied.
	MessagingServiceSID string `json:",omitempty"`
	// Schedule describes a locally simulated scheduled resource, when present.
	Schedule *SMSSchedule `json:",omitempty"`
	// Queue describes a locally simulated outgoing queue when validity is enabled.
	Queue *SMSQueue `json:",omitempty"`
	// Read status
	Read bool
	// Received date & time
	Created time.Time
	// bodyLength is the body's character count, the key of length-ordered pages.
	bodyLength int64
}

// SMSSchedule exposes only the simulation state and originally requested time.
type SMSSchedule struct {
	State string    `json:"state"`
	Due   time.Time `json:"due"`
}

// SMSQueue exposes the persisted local queue outcome, not carrier delivery.
type SMSQueue struct {
	State           string     `json:"state"`
	ValiditySeconds int        `json:"validity_seconds"`
	EnteredAt       *time.Time `json:"entered_at,omitempty"`
	Deadline        *time.Time `json:"deadline,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	ErrorCode       int        `json:"error_code,omitempty"`
	readyAt         int64
}

// SMSQueueOptions carries a validated setting snapshot into a capture transaction.
type SMSQueueOptions struct {
	ValiditySeconds  int
	HoldMilliseconds int64
	SettingsValue    string
	SettingsPresent  bool
	CheckSettings    bool
}

// SMSMailboxStats for quick SMS total/unread lookups
type SMSMailboxStats struct {
	Total  uint64
	Unread uint64
}

// WebhookRequest represents a captured inbound HTTP webhook request
//
// swagger:model WebhookRequest
type WebhookRequest struct {
	// Database ID
	ID string
	// HTTP method
	Method string
	// Request path
	Path string
	// Authority received by the listener, when retained.
	Authority string `json:",omitempty"`
	// Original escaped request path, when retained; Path remains decoded.
	EscapedPath string `json:",omitempty"`
	// Raw query string
	Query string
	// Request headers
	Headers map[string][]string
	// Request body as string
	Body string
	// Whether the original body bytes are valid UTF-8
	BodyIsUTF8 bool
	// Body size in bytes
	BodySize int64
	// Content-Type (without parameters)
	ContentType string
	// Source IP address
	SourceIP string
	// Read status
	Read bool
	// Received date & time
	Created time.Time
}

// WebhookRequestSummary is used for list views and websocket broadcasts
//
// swagger:model WebhookRequestSummary
type WebhookRequestSummary struct {
	// Database ID
	ID string
	// HTTP method
	Method string
	// Request path
	Path string
	// Content-Type (without parameters)
	ContentType string
	// Source IP address
	SourceIP string
	// Body size in bytes
	BodySize int64
	// Body snippet (up to 250 bytes)
	Snippet string
	// Whether the original snippet is valid UTF-8 and was preserved
	SnippetIsUTF8 bool
	// Read status
	Read bool
	// Received date & time
	Created time.Time
}

// WebhookMailboxStats for quick total/unread lookups
type WebhookMailboxStats struct {
	Total  uint64
	Unread uint64
}

// Metadata struct for storing message metadata
type Metadata struct {
	From                        *mail.Address          `json:"From,omitempty"`
	To                          []*mail.Address        `json:"To,omitempty"`
	Cc                          []*mail.Address        `json:"Cc,omitempty"`
	Bcc                         []*mail.Address        `json:"Bcc,omitempty"`
	BccFromEnvelope             bool                   `json:"BccFromEnvelope,omitempty"`
	ReplyTo                     []*mail.Address        `json:"ReplyTo,omitempty"`
	Username                    string                 `json:"Username,omitempty"`
	EmailStream                 string                 `json:"EmailStream,omitempty"`
	Source                      *EmailCaptureSource    `json:"Source,omitempty"`
	LocalCopy                   bool                   `json:"LocalCopy,omitempty"`
	LocalCopyRecipients         []string               `json:"LocalCopyRecipients,omitempty"`
	CapturedAt                  *int64                 `json:"CapturedAt,omitempty"`
	CaptureMetadata             map[string]string      `json:"CaptureMetadata,omitempty"`
	CaptureMetadataUnavailable  bool                   `json:"CaptureMetadataUnavailable,omitempty"`
	CaptureTagsUnavailable      bool                   `json:"CaptureTagsUnavailable,omitempty"`
	Tracking                    *EmailTracking         `json:"Tracking,omitempty"`
	TrackingUnavailable         bool                   `json:"TrackingUnavailable,omitempty"`
	DeliverySecurity            *EmailDeliverySecurity `json:"DeliverySecurity,omitempty"`
	DeliverySecurityUnavailable bool                   `json:"DeliverySecurityUnavailable,omitempty"`
}

// EmailDeliverySecurity stores application-requested settings only.
// It does not report actual transport, certificate verification or signing.
//
// swagger:model EmailDeliverySecurity
type EmailDeliverySecurity struct {
	RequireTLS          *bool `json:"require_tls,omitempty"`
	SkipTLSVerification *bool `json:"skip_tls_verification,omitempty"`
	DKIM                *bool `json:"dkim,omitempty"`
}

// ValidEmailDeliverySecurity rejects an explicitly empty object.
func ValidEmailDeliverySecurity(settings *EmailDeliverySecurity) bool {
	return settings == nil || settings.RequireTLS != nil || settings.SkipTLSVerification != nil || settings.DKIM != nil
}

// EmailTracking stores the application's requested engagement settings.
// These settings do not add trackers or imply that engagement occurred.
//
// swagger:model EmailTracking
type EmailTracking struct {
	Global     string `json:"global,omitempty"`
	Opens      *bool  `json:"opens,omitempty"`
	Links      string `json:"links,omitempty"`
	Clicks     *bool  `json:"clicks,omitempty"`
	TextClicks *bool  `json:"text_clicks,omitempty"`
}

// ValidEmailTracking bounds the supported, provider-neutral settings.
func ValidEmailTracking(tracking *EmailTracking) bool {
	if tracking == nil {
		return true
	}
	if tracking.Global == "" && tracking.Opens == nil && tracking.Links == "" && tracking.Clicks == nil && tracking.TextClicks == nil {
		return false
	}
	switch tracking.Global {
	case "", "enabled", "disabled", "html-only":
	default:
		return false
	}
	switch tracking.Links {
	case "", "none", "html-and-text", "html-only", "text-only":
		return true
	default:
		return false
	}
}

// ListUnsubscribe contains a summary of List-Unsubscribe & List-Unsubscribe-Post headers
// including validation of the link structure
type ListUnsubscribe struct {
	// List-Unsubscribe header value
	Header string
	// Detected links, maximum one email and one HTTP(S) link
	Links []string
	// Validation errors (if any)
	Errors string
	// List-Unsubscribe-Post value (if set)
	HeaderPost string
}
