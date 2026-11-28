package storage

import (
	"bytes"
	"context"
	"crypto/md5"  // #nosec
	"crypto/sha1" // #nosec
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/jhillyerd/enmime/v2"
	"github.com/leporo/sqlf"
	"github.com/lithammer/shortuuid/v4"
)

// Store will save an email to the database tables.
// The username is the authentication username of either the SMTP or HTTP client (blank for none).
// Returns the database ID of the saved message.
func Store(body *[]byte, username *string) (string, error) {
	return storeMessage(context.Background(), "", "", EmailCapture{Body: *body}, username)
}

// StoreStandaloneEmailCapture stores raw MIME and any blind envelope recipients.
func StoreStandaloneEmailCapture(capture EmailCapture, username *string) (string, error) {
	return storeMessage(context.Background(), "", "", capture, username)
}

// StoreInEnvironment atomically saves an email and its environment ownership.
func StoreInEnvironment(ctx context.Context, environmentID string, body *[]byte, username *string) (string, error) {
	if environmentID == "" {
		return "", ErrEnvironmentNotFound
	}
	return StoreEmailCaptureInEnvironment(ctx, environmentID, EmailCapture{Body: *body}, username)
}

// StoreEmailCaptureInEnvironment atomically saves an email and its capture metadata.
func StoreEmailCaptureInEnvironment(ctx context.Context, environmentID string, capture EmailCapture, username *string) (string, error) {
	if environmentID == "" {
		return "", ErrEnvironmentNotFound
	}
	return storeMessage(ctx, environmentID, "", capture, username)
}

// StoreServiceEmail saves using a previously authenticated service identity.
// The token is rechecked in the same transaction as the capture.
func StoreServiceEmail(ctx context.Context, token ServiceToken, body *[]byte, username *string) (string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return "", ErrInvalidToken
	}
	return StoreServiceEmailCapture(ctx, token, EmailCapture{Body: *body}, username)
}

// StoreServiceEmailCapture saves an email and rechecks its scoped credential.
func StoreServiceEmailCapture(ctx context.Context, token ServiceToken, capture EmailCapture, username *string) (string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return "", ErrInvalidToken
	}
	return storeMessage(ctx, token.EnvironmentID, token.ID, capture, username)
}

type preparedEmail struct {
	id, messageID, subject, snippet, correlationID string
	created                                        time.Time
	size                                           uint64
	attachments                                    int
	summarySQL, dataSQL                            string
	summaryArgs, dataArgs                          []any
	summaryJSON                                    []byte
	envelope                                       *enmime.Envelope
	metadata                                       Metadata
	tags                                           []string
	callbackSource                                 *emailCallbackSource
	callbackJobs                                   []preparedEmailCallback
}

func prepareEmail(ctx context.Context, environmentID string, capture EmailCapture, username *string) (*preparedEmail, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if capture.EmailStream != "" && !ValidEmailStreamID(capture.EmailStream) || !ValidEmailCaptureSource(capture.Source) || !validEmailLocalCopy(capture.LocalCopy, capture.LocalCopyRecipients, capture.Source) || !ValidCaptureMetadata(capture.CaptureMetadata) || !ValidEmailTracking(capture.Tracking) || !ValidEmailDeliverySecurity(capture.DeliverySecurity) || capture.DeliverySecurityUnavailable && capture.DeliverySecurity != nil {
		return nil, errors.New("invalid capture metadata")
	}
	if !ValidEmailCaptureTags(capture.Tags) {
		return nil, ErrInvalidEmailTag
	}
	body := &capture.Body
	parser := mimeparser.New()

	// Parse message body with enmime
	env, err := parser.ReadEnvelope(bytes.NewReader(*body))
	if err != nil {
		if environmentID != "" {
			logger.Log().Warn("[message] unable to parse scoped message")
			return nil, fmt.Errorf("parse message: %w", err)
		}
		logger.Log().Warnf("[message] %s", err.Error())
		if mimeparser.IsPartLimitError(err) {
			return nil, fmt.Errorf("parse message: %w", err)
		}
		return nil, nil
	}

	from := &mail.Address{}
	fromJSON := addressToSlice(env, "From")
	if len(fromJSON) > 0 {
		from = fromJSON[0]
	} else if env.GetHeader("From") != "" {
		from = &mail.Address{Name: env.GetHeader("From")}
	}

	obj := Metadata{
		From:                        from,
		To:                          addressToSlice(env, "To"),
		Cc:                          addressToSlice(env, "Cc"),
		Bcc:                         addressToSlice(env, "Bcc"),
		ReplyTo:                     addressToSlice(env, "Reply-To"),
		EmailStream:                 capture.EmailStream,
		CaptureMetadata:             maps.Clone(capture.CaptureMetadata),
		CaptureMetadataUnavailable:  capture.CaptureMetadataUnavailable,
		CaptureTagsUnavailable:      capture.CaptureTagsUnavailable,
		Tracking:                    capture.Tracking,
		TrackingUnavailable:         capture.TrackingUnavailable,
		DeliverySecurity:            capture.DeliverySecurity,
		DeliverySecurityUnavailable: capture.DeliverySecurityUnavailable,
		LocalCopy:                   capture.LocalCopy,
		LocalCopyRecipients:         append([]string(nil), capture.LocalCopyRecipients...),
	}
	if capture.Source != nil {
		obj.Source = &EmailCaptureSource{Domain: capture.Source.Domain, Recipients: append([]string(nil), capture.Source.Recipients...)}
	}
	if len(capture.BlindCopies) > 0 {
		obj.BccFromEnvelope = true
		for i := range capture.BlindCopies {
			recipient := capture.BlindCopies[i]
			obj.Bcc = append(obj.Bcc, &recipient)
		}
	}
	if username != nil {
		obj.Username = *username
	}

	messageID := strings.Trim(env.GetHeader("Message-ID"), "<>")
	created := time.Now()
	capturedAt := created.UnixMilli()
	obj.CapturedAt = &capturedAt

	// use message date instead of created date
	if config.UseMessageDates {
		if mDate, err := env.Date(); err == nil {
			created = mDate
		}
	}

	// generate the search text
	searchText := createSearchText(env, obj)

	// generate unique ID
	id := shortuuid.New()

	summaryJSON, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}

	subject := env.GetHeader("Subject")
	size := uint64(len(*body))
	inline := len(env.Inlines)
	attachments := len(env.Attachments)
	snippet := tools.CreateSnippet(env.Text, env.HTML)

	summarySQL := fmt.Sprintf(`INSERT INTO %s
		(Created, ID, MessageID, Subject, Metadata, Size, Inline, Attachments, SearchText, Read, Snippet)
	    VALUES(?,?,?,?,?,?,?,?,?,0,?)`,
		tenant("mailbox"),
	) // #nosec

	summaryArgs := []any{created.UnixMilli(), id, messageID, subject, string(summaryJSON), size, inline, attachments, searchText, snippet}
	var dataSQL string
	var dataArgs []any

	if config.Compression > 0 {
		compressed := dbEncoder.EncodeAll(*body, make([]byte, 0, size))

		if sqlDriver == "rqlite" {
			// rqlite requires a hex SQL literal for compressed binary data.
			hexStr := hex.EncodeToString(compressed)
			dataSQL = fmt.Sprintf(`INSERT INTO %s (ID, Email, Compressed) VALUES(?, x'%s', 1)`, tenant("mailbox_data"), hexStr) // #nosec
			dataArgs = []any{id}
		} else {
			dataSQL = fmt.Sprintf(`INSERT INTO %s (ID, Email, Compressed) VALUES(?, ?, 1)`, tenant("mailbox_data")) // #nosec
			dataArgs = []any{id, compressed}
		}
	} else {
		dataSQL = fmt.Sprintf(`INSERT INTO %s (ID, Email, Compressed) VALUES(?, ?, 0)`, tenant("mailbox_data")) // #nosec
		dataArgs = []any{id, string(*body)}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared := &preparedEmail{
		id: id, messageID: messageID, subject: subject, snippet: snippet,
		correlationID: env.GetHeader(CorrelationHeader), created: created,
		size: size, attachments: attachments, summarySQL: summarySQL, dataSQL: dataSQL,
		summaryArgs: summaryArgs, dataArgs: dataArgs, summaryJSON: summaryJSON, tags: append([]string(nil), capture.Tags...),
	}
	if environmentID != "" {
		// Defer callback-specific parsing until an approved event receiver exists.
		prepared.callbackSource = &emailCallbackSource{
			metadata: Metadata{To: obj.To, Cc: obj.Cc, Bcc: obj.Bcc}, recipients: capture.CallbackRecipients,
			raw:       capture.Body,
			messageID: messageID, scenario: env.GetHeader(mailevents.ScenarioHeader),
			smtpAPI: env.GetHeader(mailevents.SMTPAPIHeader), notification: env.GetHeader("X-Notification-Id"),
		}
	}
	if environmentID == "" {
		prepared.envelope, prepared.metadata = env, obj
	}
	return prepared, nil
}

func insertPreparedEmail(ctx context.Context, tx *sql.Tx, environmentID string, prepared *preparedEmail) error {
	if _, err := tx.ExecContext(ctx, prepared.summarySQL, prepared.summaryArgs...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, prepared.dataSQL, prepared.dataArgs...); err != nil {
		return err
	}
	if environmentID != "" {
		if err := addOwnership(ctx, tx, "email", prepared.id, environmentID, prepared.correlationID); err != nil {
			return err
		}
	}
	if err := insertCapturedEmailTags(ctx, tx, environmentID, prepared.id, prepared.tags); err != nil {
		return err
	}
	return insertPreparedEmailCallbacks(ctx, tx, prepared.callbackJobs)
}

func storeMessage(ctx context.Context, environmentID, tokenID string, capture EmailCapture, username *string) (string, error) {
	if sqlDriver == "rqlite" && environmentID != "" {
		return "", errors.New("scoped capture requires transactional SQLite")
	}
	prepared, err := prepareEmail(ctx, environmentID, capture, username)
	if err != nil || prepared == nil {
		return "", err
	}
	if err := prepareEmailCallbackJobs(ctx, environmentID, []*preparedEmail{prepared}); err != nil {
		return "", err
	}

	if sqlDriver == "rqlite" {
		if err := storeRqliteMessage(ctx, prepared.summarySQL, prepared.summaryArgs, prepared.dataSQL, prepared.dataArgs, prepared.id, prepared.tags); err != nil {
			return "", err
		}
	} else {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return "", err
		}
		defer func() { _ = tx.Rollback() }()
		if err := insertPreparedEmail(ctx, tx, environmentID, prepared); err != nil {
			return "", err
		}
		if environmentID != "" {
			if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
				return "", err
			}
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
	}
	if environmentID != "" {
		scopedevents.NotifyCapture(environmentID, "email", prepared.id)
		// Legacy tags, broadcasts, callbacks, and event webhooks are global.
		// Do not run them for scoped messages until those features are scoped.
		return prepared.id, nil
	}
	return finishStandaloneEmail(ctx, prepared, capture, username)
}

// finishStandaloneEmail runs the existing standalone post-capture actions.
func finishStandaloneEmail(ctx context.Context, prepared *preparedEmail, capture EmailCapture, username *string) (string, error) {
	id, messageID, subject, snippet := prepared.id, prepared.messageID, prepared.subject, prepared.snippet
	created, size, attachments := prepared.created, prepared.size, prepared.attachments
	env, obj, summaryJSON := prepared.envelope, prepared.metadata, prepared.summaryJSON
	var err error

	// extract tags using pre-set tag filters, empty slice if not set
	tags := findTagsInRawMessage(&capture.Body)

	if !config.TagsDisableXTags {
		xTagsHdr := env.GetHeader("X-Tags")
		if xTagsHdr != "" {
			// extract tags from X-Tags header
			tags = append(tags, tools.SetTagCasing(strings.Split(strings.TrimSpace(xTagsHdr), ","))...)
		}
	}

	if !config.TagsDisablePlus {
		// get tags from plus-addresses
		tags = append(tags, obj.tagsFromPlusAddresses()...)
	}

	// auto-tag by username if enabled
	if config.TagsUsername && username != nil && *username != "" {
		tags = append(tags, *username)
	}

	// extract tags from search matches, and sort and extract unique tags
	tags = sortedUniqueTags(append(tags, tagFilterMatches(id)...))

	setTags := []string{}
	if len(tags) > 0 || len(prepared.tags) > 0 {
		for _, tag := range tags {
			if _, err := addMessageTag(id, tag, ""); err != nil {
				return "", err
			}
		}
		setTags, err = getMessageTags(ctx, db, id)
		if err != nil {
			return "", err
		}
		if len(tags) > 0 {
			broadcast("update", struct {
				ID   string
				Tags []string
			}{ID: id, Tags: setTags})
		}
	}

	c := &MessageSummary{}
	if err := json.Unmarshal(summaryJSON, c); err != nil {
		return "", err
	}

	// we do not want to to broadcast null values for MetaData else this does not align
	// with the message summary documented in the API docs, so we set them to empty slices.
	if c.From == nil {
		c.From = &mail.Address{}
	}
	if c.To == nil {
		c.To = []*mail.Address{}
	}
	if c.Cc == nil {
		c.Cc = []*mail.Address{}
	}
	if c.Bcc == nil {
		c.Bcc = []*mail.Address{}
	}
	if c.ReplyTo == nil {
		c.ReplyTo = []*mail.Address{}
	}

	c.Created = created
	c.ID = id
	c.MessageID = messageID
	c.Attachments = attachments
	c.Subject = subject
	c.Size = size
	c.Tags = setTags
	c.Snippet = snippet

	broadcast("new", c)
	sendWebhook(c)

	toEmail := ""
	if len(obj.To) > 0 {
		toEmail = obj.To[0].Address
	}
	fireEmailEvents(env, toEmail)

	markDatabaseAction()

	BroadcastMailboxStats()

	logger.Log().Debugf("[db] saved message %s (%d bytes)", id, size)

	return id, nil
}

// List returns a subset of messages from the mailbox,
// sorted latest to oldest
func List(start int, beforeTS int64, limit int) ([]MessageSummary, error) {
	return listMessages(context.Background(), "", start, beforeTS, limit, nil, captureOrdering{})
}

// ListEnvironmentMessages returns messages belonging to one environment.
func ListEnvironmentMessages(environmentID string, start int, beforeTS int64, limit int) ([]MessageSummary, error) {
	return ListEnvironmentMessagesContext(context.Background(), environmentID, start, beforeTS, limit)
}

// ListEnvironmentMessagesContext stops reading when the context is canceled.
func ListEnvironmentMessagesContext(ctx context.Context, environmentID string, start int, beforeTS int64, limit int) ([]MessageSummary, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return listMessages(ctx, environmentID, start, beforeTS, limit, nil, captureOrdering{})
}

func listMessages(ctx context.Context, environmentID string, start int, beforeTS int64, limit int, after *capturePosition, ordering captureOrdering) ([]MessageSummary, error) {
	results := []MessageSummary{}
	tsStart := time.Now()

	q := sqlf.From(tenant("mailbox") + " m").
		Select(`m.Created, m.ID, m.MessageID, m.Subject, m.Metadata, m.Size, m.Attachments, m.Read, m.Snippet`).
		OrderBy(ordering.orderBy(environmentID != ""))
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "email", LegacyEnvironmentID, environmentID)
	}
	ordering.applyPosition(q, after)

	if limit > 0 {
		q = q.Limit(limit).Offset(start)
	}

	if beforeTS > 0 {
		q = q.Where("Created < ?", beforeTS)
	}

	var scanErr error
	if err := q.QueryAndClose(ctx, db, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var created float64 // use float64 for rqlite compatibility
		var id string
		var messageID string
		var subject string
		var metadataJSON string
		var size float64 // use float64 for rqlite compatibility
		var attachments int
		var read int
		var snippet string
		em := MessageSummary{}
		var meta Metadata

		err := row.Scan(&created, &id, &messageID, &subject, &metadataJSON, &size, &attachments, &read, &snippet)
		if err != nil {
			scanErr = unreadableCapture("email")
			return
		}

		if err := json.Unmarshal([]byte(metadataJSON), &meta); err != nil {
			scanErr = unreadableCapture("email")
			return
		}

		em.From = meta.From
		em.To = meta.To
		em.Cc = meta.Cc
		em.Bcc = meta.Bcc
		em.ReplyTo = meta.ReplyTo
		em.Username = meta.Username

		em.Created = time.UnixMilli(int64(created))
		em.ID = id
		em.MessageID = messageID
		em.Subject = subject
		em.Size = uint64(size)
		em.Attachments = attachments
		em.Read = read == 1
		em.Snippet = snippet
		// artificially generate ReplyTo if legacy data is missing Reply-To field
		if em.ReplyTo == nil {
			em.ReplyTo = []*mail.Address{}
		}

		results = append(results, em)
	}); err != nil {
		return nil, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, scanErr
	}

	// set tags for listed messages only
	for i, m := range results {
		tags, err := getMessageTags(ctx, db, m.ID)
		if err != nil {
			return nil, err
		}
		results[i].Tags = tags
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	markDatabaseAction()

	elapsed := time.Since(tsStart)

	logger.Log().Debugf("[db] list INBOX in %s", elapsed)

	return results, nil
}

// GetMessage returns a Message generated from the mailbox_data collection.
// If the message lacks a date header, then the received datetime is used.
func GetMessage(id string) (*Message, error) {
	return getMessage(context.Background(), id, true)
}

// ReadMessage returns a message without changing its read status.
func ReadMessage(id string) (*Message, error) {
	return ReadMessageContext(context.Background(), id)
}

// ReadMessageContext stops waiting for database work when the context is canceled.
func ReadMessageContext(ctx context.Context, id string) (*Message, error) {
	return getMessage(ctx, id, false)
}

func getMessage(ctx context.Context, id string, markRead bool) (*Message, error) {
	raw, err := GetMessageRawContext(ctx, id)
	if err != nil {
		return nil, err
	}

	r := bytes.NewReader(raw)

	parser := mimeparser.New()

	env, err := parser.ReadEnvelope(r)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Load metadata from DB
	meta, err := getMetadataContext(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unreadableCapture("email")
	}

	from := meta.From
	if from == nil {
		fromData := addressToSlice(env, "From")
		if len(fromData) > 0 {
			from = fromData[0]
		} else if env.GetHeader("From") != "" {
			from = &mail.Address{Name: env.GetHeader("From")}
		}
	}

	messageID := strings.Trim(env.GetHeader("Message-ID"), "<>")

	returnPath := strings.Trim(env.GetHeader("Return-Path"), "<>")
	if returnPath == "" && from != nil {
		returnPath = from.Address
	}

	date, err := env.Date()
	if err != nil {
		// return received datetime when message does not contain a date header
		q := sqlf.From(tenant("mailbox")).
			Select(`Created`).
			Where(`ID = ?`, id)

		if err := q.QueryAndClose(ctx, db, func(row *sql.Rows) {
			var created float64 // use float64 for rqlite compatibility

			if err := row.Scan(&created); err != nil {
				logger.Log().Errorf("[db] %s", err.Error())
				return
			}

			logger.Log().Debugf("[db] %s does not contain a date header, using received datetime", id)
			date = time.UnixMilli(int64(created))
		}); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			logger.Log().Errorf("[db] %s", err.Error())
		}
	}

	tags, err := getMessageTags(ctx, db, id)
	if err != nil {
		return nil, err
	}
	textIsGenerated := false
	for _, problem := range env.Errors {
		if problem.Name == enmime.ErrorPlainTextFromHTML && !problem.Severe && env.Text != "" {
			textIsGenerated = true
			break
		}
	}
	obj := Message{
		ID:                          id,
		MessageID:                   messageID,
		From:                        from,
		Date:                        date,
		To:                          addressToSlice(env, "To"),
		Cc:                          addressToSlice(env, "Cc"),
		Bcc:                         addressToSlice(env, "Bcc"),
		ReplyTo:                     addressToSlice(env, "Reply-To"),
		ReturnPath:                  returnPath,
		Subject:                     env.GetHeader("Subject"),
		Tags:                        tags,
		Size:                        uint64(len(raw)),
		Text:                        env.Text,
		TextIsGenerated:             textIsGenerated,
		Username:                    meta.Username,
		EmailStream:                 meta.EmailStream,
		CaptureMetadata:             meta.CaptureMetadata,
		CaptureMetadataUnavailable:  meta.CaptureMetadataUnavailable,
		CaptureTagsUnavailable:      meta.CaptureTagsUnavailable,
		Tracking:                    meta.Tracking,
		TrackingUnavailable:         meta.TrackingUnavailable,
		DeliverySecurity:            meta.DeliverySecurity,
		DeliverySecurityUnavailable: meta.DeliverySecurityUnavailable,
	}
	if meta.CapturedAt != nil {
		capturedAt := time.UnixMilli(*meta.CapturedAt).UTC()
		obj.CapturedAt = &capturedAt
	}
	if meta.Source != nil {
		obj.SourceDomain = meta.Source.Domain
	}
	if meta.LocalCopy {
		if meta.Source != nil {
			obj.LocalCopyRecipients = append([]string(nil), meta.Source.Recipients...)
		} else {
			obj.LocalCopyRecipients = append([]string(nil), meta.LocalCopyRecipients...)
		}
	}
	if meta.BccFromEnvelope {
		obj.Bcc = meta.Bcc
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	obj.HTML = env.HTML
	obj.AMPSource, obj.AMPSourceUnavailable = inspectAMPSource(env)
	obj.Inline = []Attachment{}
	obj.Attachments = []Attachment{}

	for _, i := range env.Inlines {
		if i.FileName != "" || i.ContentID != "" {
			obj.Inline = append(obj.Inline, AttachmentSummary(i))
		}
	}

	for _, i := range env.OtherParts {
		if i.FileName != "" || i.ContentID != "" {
			obj.Inline = append(obj.Inline, AttachmentSummary(i))
		}
	}

	for _, a := range env.Attachments {
		if a.FileName != "" || a.ContentID != "" {
			obj.Attachments = append(obj.Attachments, AttachmentSummary(a))
		}
	}

	// get List-Unsubscribe links if set
	obj.ListUnsubscribe = ListUnsubscribe{}
	obj.ListUnsubscribe.Links = []string{}
	if env.GetHeader("List-Unsubscribe") != "" {
		l := env.GetHeader("List-Unsubscribe")
		links, err := tools.ListUnsubscribeParser(l)
		obj.ListUnsubscribe.Header = l
		obj.ListUnsubscribe.Links = links
		if err != nil {
			obj.ListUnsubscribe.Errors = err.Error()
		}
		obj.ListUnsubscribe.HeaderPost = env.GetHeader("List-Unsubscribe-Post")
	}

	// mark message as read
	if markRead {
		if err := MarkRead([]string{id}); err != nil {
			return &obj, err
		}
	}

	markDatabaseAction()

	return &obj, nil
}

// GetMessageRaw returns an []byte of the full message
func GetMessageRaw(id string) ([]byte, error) {
	return GetMessageRawContext(context.Background(), id)
}

// GetMessageRawContext stops waiting for database work when the context is canceled.
func GetMessageRawContext(ctx context.Context, id string) ([]byte, error) {
	var i, msg string
	var compressed int
	q := sqlf.From(tenant("mailbox_data")).
		Select(`ID`).To(&i).
		Select(`Email`).To(&msg).
		Select(`Compressed`).To(&compressed).
		Where(`ID = ?`, id)
	err := q.QueryRowAndClose(ctx, db)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if i == "" {
		return nil, errors.New("message not found")
	}

	var data []byte
	if sqlDriver == "rqlite" && compressed == 1 {
		data, err = base64.StdEncoding.DecodeString(msg)
		if err != nil {
			return nil, fmt.Errorf("error decoding base64 message: %w", err)
		}
	} else {
		data = []byte(msg)
	}

	markDatabaseAction()

	if compressed == 1 {
		raw, err := dbDecoder.DecodeAll(data, nil)
		if err != nil {
			return nil, fmt.Errorf("error decompressing message: %s", err.Error())
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		return raw, err
	}

	return data, nil
}

// GetAttachmentPart returns an *enmime.Part (attachment or inline) from a message
func GetAttachmentPart(id, partID string) (*enmime.Part, error) {
	return GetAttachmentPartContext(context.Background(), id, partID)
}

// GetAttachmentPartContext stops waiting for database work when the context is canceled.
func GetAttachmentPartContext(ctx context.Context, id, partID string) (*enmime.Part, error) {
	raw, err := GetMessageRawContext(ctx, id)
	if err != nil {
		return nil, err
	}

	r := bytes.NewReader(raw)

	parser := mimeparser.New()

	env, err := parser.ReadEnvelope(r)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	for _, a := range env.Inlines {
		if a.PartID == partID {
			return a, nil
		}
	}

	for _, a := range env.OtherParts {
		if a.PartID == partID {
			return a, nil
		}
	}

	for _, a := range env.Attachments {
		if a.PartID == partID {
			return a, nil
		}
	}

	markDatabaseAction()

	return nil, errors.New("attachment not found")
}

// AttachmentSummary returns a summary of the attachment without any binary data
func AttachmentSummary(a *enmime.Part) Attachment {
	o := Attachment{}
	o.PartID = a.PartID
	o.FileName = a.FileName
	if o.FileName == "" {
		o.FileName = a.ContentID
	}
	o.ContentType = a.ContentType
	o.ContentID = a.ContentID
	o.Size = uint64(len(a.Content))

	md5Hash := md5.Sum(a.Content)   // #nosec
	sha1Hash := sha1.Sum(a.Content) // #nosec
	sha256Hash := sha256.Sum256(a.Content)

	o.Checksums.MD5 = hex.EncodeToString(md5Hash[:])
	o.Checksums.SHA1 = hex.EncodeToString(sha1Hash[:])
	o.Checksums.SHA256 = hex.EncodeToString(sha256Hash[:])

	return o
}

// LatestID returns the latest message ID
//
// If a query argument is set in the request the function will return the
// latest message matching the search
func LatestID(r *http.Request) (string, error) {
	var messages []MessageSummary
	var err error

	search := strings.TrimSpace(r.URL.Query().Get("query"))
	if search != "" {
		messages, _, err = Search(search, r.URL.Query().Get("tz"), 0, 0, 1)
		if err != nil {
			return "", err
		}
	} else {
		messages, err = List(0, 0, 1)
		if err != nil {
			return "", err
		}
	}
	if len(messages) == 0 {
		return "", errors.New("Message not found")
	}

	return messages[0].ID, nil
}

// MarkRead will mark a message as read
func MarkRead(ids []string) error {
	for _, id := range ids {
		_, err := sqlf.Update(tenant("mailbox")).
			Set("Read", 1).
			Where("ID = ?", id).
			ExecAndClose(context.Background(), db)

		if err == nil {
			logger.Log().Debugf("[db] marked message %s as read", id)
		}

		d := struct {
			ID   string
			Read bool
		}{ID: id, Read: true}

		broadcast("update", d)
	}

	BroadcastMailboxStats()

	return nil
}

// MarkAllRead will mark all messages as read
func MarkAllRead() error {
	var (
		start = time.Now()
		total = CountUnread()
	)

	_, err := sqlf.Update(tenant("mailbox")).
		Set("Read", 1).
		Where("Read = ?", 0).
		ExecAndClose(context.Background(), db)
	if err != nil {
		return err
	}

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] marked %v messages as read in %s", total, elapsed)

	BroadcastMailboxStats()

	markDatabaseAction()

	return nil
}

// MarkAllUnread will mark all messages as unread
func MarkAllUnread() error {
	var (
		start = time.Now()
		total = CountRead()
	)

	_, err := sqlf.Update(tenant("mailbox")).
		Set("Read", 0).
		Where("Read = ?", 1).
		ExecAndClose(context.Background(), db)
	if err != nil {
		return err
	}

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] marked %v messages as unread in %s", total, elapsed)

	BroadcastMailboxStats()

	markDatabaseAction()

	return nil
}

// MarkUnread will mark a message as unread
func MarkUnread(ids []string) error {
	for _, id := range ids {
		_, err := sqlf.Update(tenant("mailbox")).
			Set("Read", 0).
			Where("ID = ?", id).
			ExecAndClose(context.Background(), db)

		if err == nil {
			logger.Log().Debugf("[db] marked message %s as unread", id)
		}

		markDatabaseAction()

		d := struct {
			ID   string
			Read bool
		}{ID: id, Read: false}

		broadcast("update", d)
	}

	BroadcastMailboxStats()

	return nil
}

// DeleteMessages deletes one or more messages in bulk
func DeleteMessages(ids []string) error {
	return deleteMessagesWithLease(ids, "")
}

// DeleteMessagesForMaildropLease deletes marked POP3 messages while the session lease remains current.
// Uses maildropLeaseMutationBound so a hung/blocked store fail-closes instead of
// blocking QUIT UPDATE indefinitely.
func DeleteMessagesForMaildropLease(ids []string, leaseToken string) error {
	ctx, cancel := context.WithTimeout(context.Background(), maildropLeaseMutationBound)
	defer cancel()
	if err := invokeMaildropLeaseOpHook(ctx, "delete"); err != nil {
		return err
	}
	return deleteMessagesWithLeaseContext(ctx, ids, leaseToken)
}

func deleteMessagesWithLease(ids []string, leaseToken string) error {
	return deleteMessagesWithLeaseContext(context.Background(), ids, leaseToken)
}

func deleteMessagesWithLeaseContext(ctx context.Context, ids []string, leaseToken string) error {
	if len(ids) == 0 {
		return nil
	}

	start := time.Now()
	var toDelete []string
	var totalSize uint64
	var err error
	if sqlDriver == "rqlite" {
		toDelete, totalSize, err = deleteRqliteMessages(ctx, ids, leaseToken)
	} else {
		toDelete, totalSize, err = deleteSQLiteMessagesInEnvironmentWithPolicyContext(ctx, ids, "", pinFail, leaseToken)
	}
	if err != nil {
		return err
	}
	if len(toDelete) == 0 {
		return nil
	}

	markDatabaseAction()
	addDeletedSize(totalSize)

	logMessagesDeleted(len(toDelete))

	elapsed := time.Since(start)

	messages := "messages"
	if len(toDelete) == 1 {
		messages = "message"
	}

	logger.Log().Debugf("[db] deleted %d %s in %s", len(toDelete), messages, elapsed)

	BroadcastMailboxStats()

	// broadcast individual message deletions
	for _, id := range toDelete {
		d := struct {
			ID string
		}{ID: id}

		broadcast("delete", d)
	}

	return nil
}

func deleteSQLiteMessages(ids []string) ([]string, uint64, error) {
	return deleteSQLiteMessagesInEnvironment(ids, "")
}

func deleteSQLiteMessagesInEnvironment(ids []string, environmentID string) ([]string, uint64, error) {
	return deleteSQLiteMessagesInEnvironmentWithPolicy(ids, environmentID, pinFail, "")
}

func deleteSQLiteMessagesInEnvironmentWithPolicy(ids []string, environmentID string, policy pinConflictPolicy, leaseToken string) ([]string, uint64, error) {
	return deleteSQLiteMessagesInEnvironmentWithPolicyContext(context.Background(), ids, environmentID, policy, leaseToken)
}

func deleteSQLiteMessagesInEnvironmentWithPolicyContext(ctx context.Context, ids []string, environmentID string, policy pinConflictPolicy, leaseToken string) ([]string, uint64, error) {
	if len(ids) == 0 {
		return nil, 0, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}

	condition := `m.ID IN (?` + strings.Repeat(",?", len(args)-1) + `)`
	if environmentID != "" {
		condition += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	return deleteSQLiteMessagesMatchingWithPolicyContext(ctx, condition, args, policy, leaseToken)
}

func deleteSQLiteMessagesMatching(condition string, args []any) ([]string, uint64, error) {
	return deleteSQLiteMessagesMatchingWithPolicy(condition, args, pinFail, "")
}

func deleteSQLiteMessagesMatchingWithPolicy(condition string, args []any, policy pinConflictPolicy, leaseToken string) ([]string, uint64, error) {
	return deleteSQLiteMessagesMatchingWithPolicyContext(context.Background(), condition, args, policy, leaseToken)
}

func deleteSQLiteMessagesMatchingWithPolicyContext(ctx context.Context, condition string, args []any, policy pinConflictPolicy, leaseToken string) ([]string, uint64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	sql := fmt.Sprintf(`SELECT m.ID, m.Size FROM %s m WHERE %s`, tenant("mailbox"), condition) // #nosec
	rows, err := tx.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	selected := []string{}
	sizes := map[string]uint64{}

	for rows.Next() {
		var id string
		var size float64 // use float64 for rqlite compatibility

		if err := rows.Scan(&id, &size); err != nil {
			return nil, 0, err
		}

		selected = append(selected, id)
		sizes[id] = uint64(size)
	}

	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = rows.Close(); err != nil {
		return nil, 0, err
	}

	now := time.Now().UnixMilli()
	toDelete, err := applyPinPolicy(ctx, tx, selected, policy, leaseToken, now)
	if err != nil {
		return nil, 0, err
	}
	if len(toDelete) == 0 {
		return nil, 0, nil // nothing to delete
	}
	if err := invokeMaildropLeaseMutationHook("delete-after-guard"); err != nil {
		return nil, 0, err
	}

	var totalSize uint64
	args = make([]any, len(toDelete))
	for i, id := range toDelete {
		args[i] = id
		totalSize += sizes[id]
	}

	tables := []string{"mailbox", "mailbox_data", "message_tags"}

	for i, t := range tables {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		sql = fmt.Sprintf(`DELETE FROM %s WHERE ID IN (?%s)`, tenant(t), strings.Repeat(",?", len(toDelete)-1))

		_, err = tx.ExecContext(ctx, sql, args...) // #nosec
		if err != nil {
			return nil, 0, err
		}
		if i == 0 {
			if err := invokeMaildropLeaseMutationHook("delete-mid"); err != nil {
				return nil, 0, err
			}
		}
	}
	if err := pruneUnusedTagsWith(tx); err != nil {
		return nil, 0, err
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return toDelete, totalSize, nil
}

// DeleteAllMessages will delete all messages from a mailbox
func DeleteAllMessages() error {
	start := time.Now()
	var total int
	var err error
	if sqlDriver == "rqlite" {
		total, err = deleteAllRqliteMessages(context.Background())
	} else {
		total, err = deleteAllSQLiteMessages()
	}
	if err != nil {
		return err
	}

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] deleted %d messages in %s", total, elapsed)

	vacuumDb()

	markDatabaseAction()
	if err := SettingPut("DeletedSize", "0"); err != nil {
		logger.Log().Warnf("[db] %s", err.Error())
	}

	logMessagesDeleted(total)

	BroadcastMailboxStats()

	broadcast("truncate", nil)

	return nil
}

func deleteAllSQLiteMessages() (int, error) {
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := assertNoActiveMaildropLease(ctx, tx, time.Now().UnixMilli()); err != nil {
		return 0, err
	}
	var total int
	if err := sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		QueryRowAndClose(context.TODO(), tx); err != nil {
		return 0, err
	}

	tables := []string{"mailbox", "mailbox_data", "tags", "message_tags"}

	for _, t := range tables {
		sql := fmt.Sprintf(`DELETE FROM %s`, tenant(t)) // #nosec
		_, err := tx.Exec(sql)
		if err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// GetMetadata retrieves the metadata for a message by its ID
func GetMetadata(id string) (Metadata, error) {
	return getMetadataContext(context.Background(), id)
}

func getMetadataContext(ctx context.Context, id string) (Metadata, error) {
	var metadataJSON string
	row := db.QueryRowContext(ctx, fmt.Sprintf("SELECT Metadata FROM %s WHERE ID = ?", tenant("mailbox")), id)
	if err := row.Scan(&metadataJSON); err != nil {
		return Metadata{}, err
	}
	return decodeEmailMetadata(metadataJSON)
}

func decodeEmailMetadata(metadataJSON string) (Metadata, error) {
	var meta Metadata
	if !validDeliverySecurityEnvelope([]byte(metadataJSON)) {
		return Metadata{}, unreadableCapture("email")
	}
	if err := json.Unmarshal([]byte(metadataJSON), &meta); err != nil {
		return Metadata{}, err
	}
	if meta.EmailStream != "" && !ValidEmailStreamID(meta.EmailStream) || !ValidEmailCaptureSource(meta.Source) || !validEmailLocalCopy(meta.LocalCopy, meta.LocalCopyRecipients, meta.Source) || !validEmailSourceEnvelope([]byte(metadataJSON)) || !ValidCaptureMetadata(meta.CaptureMetadata) || !ValidEmailTracking(meta.Tracking) || !ValidEmailDeliverySecurity(meta.DeliverySecurity) || meta.DeliverySecurityUnavailable && meta.DeliverySecurity != nil {
		return Metadata{}, unreadableCapture("email")
	}
	if (meta.Source != nil || meta.LocalCopy) && meta.CapturedAt == nil || meta.CapturedAt != nil && (*meta.CapturedAt < minEmailCaptureUnixMillis || *meta.CapturedAt > maxEmailCaptureUnixMillis) {
		return Metadata{}, unreadableCapture("email")
	}
	return meta, nil
}
