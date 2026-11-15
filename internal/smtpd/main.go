// Package smtpd is the SMTP daemon
package smtpd

import (
	"bytes"
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/stats"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"
)

var (
	// DisableReverseDNS allows rDNS to be disabled
	DisableReverseDNS bool

	warningResponse = regexp.MustCompile(`^4\d\d `)
	errorResponse   = regexp.MustCompile(`^5\d\d `)
)

func mimePartLimitRejection(err error) error {
	if !mimeparser.IsPartLimitError(err) {
		return nil
	}
	stats.LogSMTPRejected()
	return errors.New("554 5.6.0 message exceeds MIME part limit")
}

func smtpCaptureError(err error, environmentID string) error {
	if limitErr := mimePartLimitRejection(err); limitErr != nil {
		return limitErr
	}
	if errors.Is(err, storage.ErrEmailRecipientSuppressed) {
		stats.LogSMTPRejected()
		return errors.New("550 5.7.1 recipient suppressed in this local environment")
	}
	if errors.Is(err, storage.ErrInvalidToken) {
		return serviceauth.ErrUnauthorized
	}
	if errors.Is(err, storage.ErrInvalidCorrelationID) {
		return errors.New("550 5.5.0 invalid correlation ID")
	}
	if errors.Is(err, storage.ErrScheduledEmailLimit) {
		return errors.New("452 4.3.1 scheduled capture queue is full")
	}
	if errors.Is(err, storage.ErrScheduledEmailBatchLimit) {
		return errors.New("452 4.3.1 scheduled batch capacity is exhausted")
	}
	if errors.Is(err, storage.ErrScheduledEmailBatchNotFound) || errors.Is(err, storage.ErrScheduledEmailBatchExpired) || errors.Is(err, storage.ErrScheduledEmailBatchConflict) || errors.Is(err, storage.ErrScheduledEmailBatchTooLate) {
		stats.LogSMTPRejected()
		return errors.New("550 5.6.0 invalid or unavailable scheduled batch")
	}
	if errors.Is(err, storage.ErrEmailCallbackQueueFull) || errors.Is(err, storage.ErrEmailCallbackUnavailable) {
		return errors.New("452 4.3.1 email callback service is unavailable")
	}
	if errors.Is(err, storage.ErrEmailBatchTooLarge) || errors.Is(err, storage.ErrEmailCallbackTooLarge) {
		return errors.New("552 5.3.4 scheduled capture exceeds size limits")
	}
	if environmentID != "" {
		logger.Log().Error("[db] error storing scoped message")
	} else {
		logger.Log().Errorf("[db] error storing message: %s", err.Error())
	}
	return err
}

// MailHandler handles the incoming message to store in the database
func mailHandler(origin net.Addr, from string, to []string, data []byte, smtpUser *string) (string, error) {
	if config.OpenWorkspace {
		environmentID, err := serviceauth.OpenEnvironment(context.Background(), "")
		if err != nil {
			return "", err
		}
		return saveToDatabase(origin, from, to, data, nil, environmentID, nil)
	}
	if config.SharedAuthEnabled() {
		if smtpUser == nil || !strings.HasPrefix(*smtpUser, "mpt_") {
			return "", serviceauth.ErrUnauthorized
		}
		token, err := storage.ActiveServiceToken(context.Background(), strings.TrimPrefix(*smtpUser, "mpt_"))
		if err != nil || !token.Role.Allows(access.WriteMessages) {
			return "", serviceauth.ErrUnauthorized
		}
		username := "smtp"
		return saveToDatabase(origin, from, to, data, &username, token.EnvironmentID, &token)
	}
	return SaveToDatabase(origin, from, to, data, smtpUser)
}

// SaveToDatabase will attempt to save a message to the database
func SaveToDatabase(origin net.Addr, from string, to []string, data []byte, smtpUser *string) (string, error) {
	return saveToDatabase(origin, from, to, data, smtpUser, "", nil)
}

func saveToDatabase(origin net.Addr, from string, to []string, data []byte, smtpUser *string, environmentID string, captureToken *storage.ServiceToken) (string, error) {
	if !config.SMTPStrictRFCHeaders && bytes.Contains(data, []byte("\r\r\n")) {
		// replace all <CR><CR><LF> (\r\r\n) with <CR><LF> (\r\n)
		// @see https://github.com/coreydaley/messagepit/issues/87 & https://github.com/coreydaley/messagepit/issues/153
		data = bytes.ReplaceAll(data, []byte("\r\r\n"), []byte("\r\n"))
	}

	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		if environmentID != "" {
			logger.Log().Warn("[smtpd] error parsing scoped message")
		} else {
			logger.Log().Warnf("[smtpd] error parsing message: %s", err.Error())
		}
		stats.LogSMTPRejected()
		return "", err
	}
	data, containerData, containerPresent, err := mailgun.UnwrapRecipientVariableContainer(data)
	if err != nil {
		if limitErr := mimePartLimitRejection(err); limitErr != nil {
			return "", limitErr
		}
		stats.LogSMTPRejected()
		return "", errors.New("550 5.6.0 invalid recipient-variable container")
	}
	if containerPresent {
		msg, err = mail.ReadMessage(bytes.NewReader(data))
		if err != nil {
			stats.LogSMTPRejected()
			return "", errors.New("550 5.6.0 invalid recipient-variable container")
		}
	}
	dropMessage, dropValid := smtpDropMessage(msg.Header)
	// Ambiguous input must never reach an automatic SMTP delivery path.
	skipAutomaticDelivery := environmentID != "" || dropMessage || !dropValid
	if !dropValid && environmentID == "" && (config.SMTPRelayAll || config.SMTPRelayMatchingRegexp != nil || config.SMTPForwardConfig.Host != "") {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.6.0 invalid test-mode header")
	}
	now := time.Now()
	var due time.Time
	schedule := textproto.MIMEHeader(msg.Header).Values("X-Mailgun-Deliver-By")
	if len(schedule) > 1 {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.6.0 invalid scheduled capture time")
	}
	if len(schedule) == 1 {
		due, err = mailadapter.ParseScheduledTime(schedule[0], now)
		if err != nil {
			stats.LogSMTPRejected()
			return "", errors.New("550 5.6.0 invalid scheduled capture time")
		}
	}
	options, err := parseSMTPAPI(msg.Header, to, now, environmentID != "")
	if err != nil || options.scheduled && len(schedule) != 0 {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.6.0 invalid SMTP API routing or schedule")
	}
	recipientVariables := textproto.MIMEHeader(msg.Header).Values("X-Mailgun-Recipient-Variables")
	if len(recipientVariables) > 1 || (len(recipientVariables) != 0 || containerPresent) && options.expanded {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.6.0 invalid or conflicting recipient variables")
	}
	personalized := len(recipientVariables) != 0 || containerPresent
	if !personalized && !options.expanded {
		var templated bool
		data, templated, err = mailgun.RenderMIMETemplate(context.Background(), environmentID, data)
		if err != nil {
			stats.LogSMTPRejected()
			if errors.Is(err, mailgun.ErrMIMETemplateInvalid) {
				return "", errors.New("550 5.6.0 invalid or unavailable email template")
			}
			return "", smtpCaptureError(err, environmentID)
		}
		if templated {
			msg, err = mail.ReadMessage(bytes.NewReader(data))
			if err != nil {
				stats.LogSMTPRejected()
				return "", errors.New("550 5.6.0 invalid email template output")
			}
		}
	}
	deliverySecurity, deliverySecurityUnavailable := mailgun.MIMEHeaderDeliverySecurity(msg.Header)
	// The local relay and forwarder cannot guarantee these per-message policies.
	if !skipAutomaticDelivery && (deliverySecurity != nil || deliverySecurityUnavailable) && (config.SMTPRelayAll || config.SMTPRelayMatchingRegexp != nil || config.SMTPForwardConfig.Host != "") {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.7.0 requested delivery security is unavailable with SMTP relay or forwarding")
	}
	if options.scheduled && !options.expanded {
		due = options.globalDue
	}
	if options.expanded && len(schedule) != 0 {
		for i := range options.due {
			options.due[i] = due
		}
	}
	if (!due.IsZero() || options.expanded || personalized || options.batchID != "") && environmentID == "" && (config.SMTPRelayAll || config.SMTPRelayMatchingRegexp != nil || config.SMTPForwardConfig.Host != "") {
		stats.LogSMTPRejected()
		return "", errors.New("550 5.7.0 scheduled capture unavailable with SMTP relay or forwarding")
	}
	if options.batchID != "" {
		skipAutomaticDelivery = true
	}

	// check / set the Return-Path based on SMTP from
	returnPath := strings.Trim(msg.Header.Get("Return-Path"), "<>")
	if returnPath != from {
		data, err = tools.SetMessageHeader(data, "Return-Path", "<"+from+">")
		if err != nil {
			return "", err
		}
	}

	messageID := strings.Trim(msg.Header.Get("Message-ID"), "<>")

	// add a message ID if not set
	if messageID == "" {
		// generate unique ID
		messageID = shortuuid.New() + "@messagepit"
		// add unique ID
		data = append([]byte("Message-ID: <"+messageID+">\r\n"), data...)
	} else if due.IsZero() && !options.expanded && !personalized && options.batchID == "" && config.IgnoreDuplicateIDs && environmentID == "" {
		if storage.MessageIDExists(messageID) {
			logger.Log().Debugf("[smtpd] duplicate message found, ignoring %s", messageID)
			stats.LogSMTPIgnored()
			return "", nil
		}
	}
	if options.expanded || personalized {
		var captures []storage.TimedEmailCapture
		if personalized {
			captures, err = smtpVariableRecipientCaptures(environmentID, data, to, due, containerData)
		} else {
			captures, err = smtpAPIRecipientCaptures(data, msg.Header, options, environmentID)
		}
		if err != nil {
			if errors.Is(err, errSMTPAPI) || errors.Is(err, mailadapter.ErrPersonalizedMIME) {
				stats.LogSMTPRejected()
				if personalized {
					return "", errors.New("550 5.6.0 invalid recipient-variable capture")
				}
				return "", errors.New("550 5.6.0 invalid SMTP API routing or schedule")
			}
			return "", smtpCaptureError(err, environmentID)
		}
		if environmentID != "" {
			recipients := options.recipients
			if personalized {
				recipients, err = smtpExpandedRecipients(to)
				if err != nil {
					return "", smtpCaptureError(err, environmentID)
				}
			}
			if len(recipients) != len(captures) {
				return "", smtpCaptureError(errSMTPAPI, environmentID)
			}
			for i, recipient := range recipients {
				captures[i].Capture.CallbackRecipients = []string{mailaddress.Spec(recipient.Address)}
			}
		}
		tokenID := ""
		if captureToken != nil {
			tokenID = captureToken.ID
		}
		var id string
		if options.batchID != "" {
			id, err = storage.StoreSMTPTimedCapturesInBatch(context.Background(), environmentID, tokenID, options.batchID, captures, smtpUser, environmentID == "" && config.IgnoreDuplicateIDs, environmentID != "" && !options.bypassList)
		} else if environmentID != "" && !options.bypassList {
			id, err = storage.StoreSMTPTimedCapturesRejectingSuppressions(context.Background(), environmentID, tokenID, captures, smtpUser)
		} else {
			id, err = storage.StoreSMTPTimedCaptures(context.Background(), environmentID, tokenID, captures, smtpUser, environmentID == "" && config.IgnoreDuplicateIDs)
		}
		if err != nil {
			return "", smtpCaptureError(err, environmentID)
		}
		if id == "" {
			stats.LogSMTPIgnored()
			return "", nil
		}
		stats.LogSMTPAccepted(len(data))
		return id, nil
	}

	// Standalone relay and forwarding happen before storage, so check the new
	// part limit before either can send a message that storage would reject.
	if environmentID == "" && (config.SMTPRelayAll || config.SMTPRelayMatchingRegexp != nil || config.SMTPForwardConfig.Host != "") {
		_, parseErr := mimeparser.New().ReadEnvelope(bytes.NewReader(data))
		if limitErr := mimePartLimitRejection(parseErr); limitErr != nil {
			return "", limitErr
		}
	}

	// if enabled, this may conditionally relay the email through to the preconfigured smtp server
	if relayErr := func() error {
		if skipAutomaticDelivery {
			return nil
		}
		return autoRelayMessage(from, to, &data)
	}(); relayErr != nil {
		logger.Log().Error(relayErr.Error())

		if config.SMTPRelayConfig.ForwardSMTPErrors {
			for {
				unwrappedErr := errors.Unwrap(relayErr)
				if unwrappedErr == nil {
					break
				}
				relayErr = unwrappedErr
			}
			return "", relayErr
		}
	}

	// if enabled, this will forward a copy to preconfigured addresses
	if forwardErr := func() error {
		if skipAutomaticDelivery {
			return nil
		}
		return autoForwardMessage(from, &data)
	}(); forwardErr != nil {
		logger.Log().Error(forwardErr.Error())

		if config.SMTPForwardConfig.ForwardSMTPErrors {
			for {
				unwrappedErr := errors.Unwrap(forwardErr)
				if unwrappedErr == nil {
					break
				}
				forwardErr = unwrappedErr
			}
			return "", forwardErr
		}
	}

	// build array of all addresses in the header to compare to the []to array
	emails, hasBccHeader := scanAddressesInHeader(msg.Header)

	missingAddresses := []string{}
	for _, a := range to {
		// loop through passed email addresses to check if they are in the headers
		if recipient, err := mail.ParseAddress(a); err == nil {
			_, ok := emails[mailaddress.Key(recipient.Address)]
			if !ok {
				missingAddresses = append(missingAddresses, a)
			}
		} else if environmentID != "" {
			logger.Log().Warn("[smtpd] ignoring invalid scoped recipient")
		} else {
			logger.Log().Warnf("[smtpd] ignoring invalid email address: %s", a)
		}
	}

	// add missing email addresses to Bcc (eg: Laravel doesn't include these in the headers)
	if len(missingAddresses) > 0 {
		bccVal := strings.Join(missingAddresses, ", ")
		if hasBccHeader {
			b := msg.Header.Get("Bcc")
			bccVal = b + ", " + bccVal
		}

		data, err = tools.SetMessageHeader(data, "Bcc", bccVal)
		if err != nil {
			return "", err
		}

		if environmentID != "" {
			logger.Log().Debug("[smtpd] added missing scoped recipients to Bcc header")
		} else {
			logger.Log().Debugf("[smtpd] added missing addresses to Bcc header: %s", strings.Join(missingAddresses, ", "))
		}
	}

	metadata, unavailable := smtpApplicationMetadata(msg.Header)
	tags, tagsUnavailable := smtpApplicationTags(msg.Header)
	tracking, trackingUnavailable := smtpTracking(msg.Header)
	capture := storage.EmailCapture{Body: data, CaptureMetadata: metadata, CaptureMetadataUnavailable: unavailable, Tags: tags, CaptureTagsUnavailable: tagsUnavailable, Tracking: tracking, TrackingUnavailable: trackingUnavailable, DeliverySecurity: deliverySecurity, DeliverySecurityUnavailable: deliverySecurityUnavailable}
	if environmentID != "" {
		capture.CallbackRecipients = make([]string, 0, len(to))
		for _, value := range to {
			recipient, err := mail.ParseAddress(value)
			if err != nil {
				return "", smtpCaptureError(err, environmentID)
			}
			capture.CallbackRecipients = append(capture.CallbackRecipients, mailaddress.Spec(recipient.Address))
		}
	}
	var id string
	if options.batchID != "" {
		tokenID := ""
		if captureToken != nil {
			tokenID = captureToken.ID
		}
		id, err = storage.StoreSMTPTimedCapturesInBatch(context.Background(), environmentID, tokenID, options.batchID, []storage.TimedEmailCapture{{Capture: capture, Due: due}}, smtpUser, environmentID == "" && config.IgnoreDuplicateIDs, environmentID != "" && !options.bypassList)
	} else if !due.IsZero() {
		tokenID := ""
		if captureToken != nil {
			tokenID = captureToken.ID
		}
		var item storage.ScheduledEmail
		if environmentID != "" && !options.bypassList {
			item, err = storage.QueueEmailCapturesRejectingSuppressions(context.Background(), environmentID, tokenID, []storage.EmailCapture{capture}, smtpUser, due)
		} else if environmentID == "" && config.IgnoreDuplicateIDs {
			item, err = storage.QueueStandaloneUniqueEmailCapture(context.Background(), capture, smtpUser, due)
		} else {
			item, err = storage.QueueEmailCaptures(context.Background(), environmentID, tokenID, []storage.EmailCapture{capture}, smtpUser, due)
		}
		id = item.ID
	} else if environmentID != "" {
		if !options.bypassList {
			tokenID := ""
			if captureToken != nil {
				tokenID = captureToken.ID
			}
			id, err = storage.StoreEmailCaptureRejectingSuppressions(context.Background(), environmentID, tokenID, capture, smtpUser)
		} else if captureToken != nil {
			id, err = storage.StoreServiceEmailCapture(context.Background(), *captureToken, capture, smtpUser)
		} else {
			id, err = storage.StoreEmailCaptureInEnvironment(context.Background(), environmentID, capture, smtpUser)
		}
	} else {
		id, err = storage.StoreStandaloneEmailCapture(capture, smtpUser)
	}
	if err != nil {
		return "", smtpCaptureError(err, environmentID)
	}
	if options.batchID != "" && id == "" {
		stats.LogSMTPIgnored()
		return "", nil
	}

	stats.LogSMTPAccepted(len(data))

	data = nil // avoid memory leaks

	if environmentID != "" {
		logger.Log().Debugf("[smtpd] received scoped message (%s)", cleanIP(origin))
	} else {
		logger.Log().Debugf("[smtpd] received (%s) from:%s subject:%q", cleanIP(origin), from, msg.Header.Get("Subject"))
	}

	return id, err
}

func authHandler(remoteAddr net.Addr, mechanism string, username []byte, password []byte, _ []byte) (bool, error) {
	if config.SharedAuthEnabled() {
		token, err := serviceauth.Authenticate(context.Background(), string(password))
		return err == nil && (string(username) == "mpt_"+token.ID || subtle.ConstantTimeCompare(username, password) == 1), nil
	}
	allow := auth.SMTPCredentials.Match(string(username), string(password))
	if allow {
		logger.Log().Debugf("[smtpd] allow %s authentication from:%s", mechanism, cleanIP(remoteAddr))
	} else {
		logger.Log().Warnf("[smtpd] deny %s authentication from:%s", mechanism, cleanIP(remoteAddr))
	}

	return allow, nil
}

// Retain only the credential ID, including when the client uses its secret as the username.
func scopedSMTPIdentity(username []byte) string {
	if separator := bytes.IndexByte(username, '.'); separator >= 0 {
		username = username[:separator]
	}
	return string(username)
}

// Allow any username and password
func authHandlerAny(remoteAddr net.Addr, mechanism string, _ []byte, _ []byte, _ []byte) (bool, error) {
	logger.Log().Debugf("[smtpd] allow %s authentication from:%s", mechanism, cleanIP(remoteAddr))

	return true, nil
}

// HandlerRcpt used to optionally restrict recipients based on `--smtp-allowed-recipients`
func handlerRcpt(remoteAddr net.Addr, from string, to string) bool {
	if config.SMTPAllowedRecipientsRegexp == nil {
		return true
	}

	result := config.SMTPAllowedRecipientsRegexp.MatchString(to)

	if !result {
		if config.WorkspaceEnabled() {
			logger.Log().Warnf("[smtpd] rejected scoped recipient (%s)", cleanIP(remoteAddr))
		} else {
			logger.Log().Warnf("[smtpd] rejected message to %s from %s (%s)", to, from, cleanIP(remoteAddr))
		}
		stats.LogSMTPRejected()
	}

	return result
}

// Listen starts the SMTPD server
func Listen() error {
	if config.SMTPAuthAllowInsecure {
		if auth.SMTPCredentials != nil {
			logger.Log().Info("[smtpd] enabling login authentication (insecure)")
		} else if config.SMTPAuthAcceptAny {
			logger.Log().Info("[smtpd] enabling any authentication (insecure)")
		}
	} else {
		if auth.SMTPCredentials != nil {
			logger.Log().Info("[smtpd] enabling login authentication")
		} else if config.SMTPAuthAcceptAny {
			logger.Log().Info("[smtpd] enabling any authentication")
		}
	}

	return listenAndServe(config.SMTPListen, mailHandler, authHandler)
}

// Translate the smtpd verb from READ/WRITE
func verbLogTranslator(verb string) string {
	if verb == "READ" {
		return "received"
	}

	return "response"
}

func logSMTPRead(remoteIP, verb, line string) {
	if config.WorkspaceEnabled() {
		line = "[command details redacted]"
	}
	logger.Log().Debugf("[smtpd] %s (%s) %s", verbLogTranslator(verb), remoteIP, line)
}

func logSMTPWrite(remoteIP, verb, line string) {
	warning, failure := warningResponse.MatchString(line), errorResponse.MatchString(line)
	shared := config.WorkspaceEnabled()
	if shared {
		if len(line) >= 3 && line[0] >= '0' && line[0] <= '9' && line[1] >= '0' && line[1] <= '9' && line[2] >= '0' && line[2] <= '9' {
			line = line[:3] + " [response details redacted]"
		} else {
			line = "[response details redacted]"
		}
	}
	if warning {
		logger.Log().Warnf("[smtpd] %s (%s) %s", verbLogTranslator(verb), remoteIP, line)
		if !shared {
			storage.BroadcastClientError("warning", "smtpd", remoteIP, line)
		}
	} else if failure {
		logger.Log().Errorf("[smtpd] %s (%s) %s", verbLogTranslator(verb), remoteIP, line)
		if !shared {
			storage.BroadcastClientError("error", "smtpd", remoteIP, line)
		}
	} else {
		logger.Log().Debugf("[smtpd] %s (%s) %s", verbLogTranslator(verb), remoteIP, line)
	}
}

func listenAndServe(addr string, handler MsgIDHandler, authHandler AuthHandler) error {

	socketAddr, perm, isSocket := tools.UnixSocket(addr)

	Debug = true // to enable MessagePit logging
	srv := &Server{
		Addr:                     addr,
		MsgIDHandler:             handler,
		HandlerRcpt:              handlerRcpt,
		AppName:                  "MessagePit",
		Hostname:                 "",
		AuthHandler:              nil,
		AuthRequired:             false,
		MaxRecipients:            config.SMTPMaxRecipients,
		IgnoreRejectedRecipients: config.SMTPIgnoreRejectedRecipients,
		DisableReverseDNS:        DisableReverseDNS,
		LogRead:                  logSMTPRead,
		LogWrite:                 logSMTPWrite,
	}

	if config.Label != "" {
		srv.AppName = fmt.Sprintf("MessagePit (%s)", config.Label)
	}

	if config.SMTPAuthAllowInsecure {
		srv.AuthMechs = map[string]bool{
			"CRAM-MD5": false,
			"PLAIN":    true,
			"LOGIN":    true,
		}
	}

	if config.WorkspaceEnabled() {
		srv.MaxSize = 10 << 20
	}
	if config.SharedAuthEnabled() {
		srv.AuthMechs = map[string]bool{"CRAM-MD5": false}
		if config.SMTPAuthAllowInsecure {
			srv.AuthMechs["PLAIN"] = true
			srv.AuthMechs["LOGIN"] = true
		}
		srv.AuthHandler = authHandler
		srv.AuthIdentity = scopedSMTPIdentity
		srv.AuthRequired = true
	} else if auth.SMTPCredentials != nil {
		srv.AuthMechs = map[string]bool{
			"CRAM-MD5": false,
			"PLAIN":    true,
			"LOGIN":    true,
		}
		srv.AuthHandler = authHandler
		srv.AuthRequired = true
	} else if config.SMTPAuthAcceptAny {
		srv.AuthMechs = map[string]bool{
			"CRAM-MD5": false,
			"PLAIN":    true,
			"LOGIN":    true,
		}
		srv.AuthHandler = authHandlerAny
	}

	if config.SMTPTLSCert != "" {
		srv.TLSRequired = config.SMTPRequireSTARTTLS
		srv.TLSListener = config.SMTPRequireTLS // if true overrules srv.TLSRequired
		if err := srv.ConfigureTLS(config.SMTPTLSCert, config.SMTPTLSKey); err != nil {
			return err
		}
	}

	if isSocket {
		srv.Addr = socketAddr
		srv.Protocol = "unix"
		srv.SocketPerm = perm

		if err := tools.PrepareSocket(srv.Addr); err != nil {
			storage.Close()
			return err
		}

		// delete the Unix socket file on exit
		storage.AddTempFile(srv.Addr)

		logger.Log().Infof("[smtpd] starting on %s", config.SMTPListen)
	} else {
		smtpType := "no encryption"

		if config.SMTPTLSCert != "" {
			if config.SMTPRequireTLS {
				smtpType = "SSL/TLS required"
			} else if config.SMTPRequireSTARTTLS {
				smtpType = "STARTTLS required"
			} else {
				smtpType = "STARTTLS optional"
				if !config.SMTPAuthAllowInsecure && auth.SMTPCredentials != nil {
					smtpType = "STARTTLS required"
				}
			}
		}

		logger.Log().Infof("[smtpd] starting on %s (%s)", config.SMTPListen, smtpType)
	}

	return srv.ListenAndServe()
}

func cleanIP(i net.Addr) string {
	parts := strings.Split(i.String(), ":")

	return parts[0]
}

// Returns the parsed mailbox identities in To, Cc and Bcc, and whether a
// parseable Bcc field is present.
func scanAddressesInHeader(h mail.Header) (map[string]bool, bool) {
	emails := make(map[string]bool)
	hasBccHeader := false

	if recipients, err := h.AddressList("To"); err == nil {
		for _, r := range recipients {
			emails[mailaddress.Key(r.Address)] = true
		}
	}

	if recipients, err := h.AddressList("Cc"); err == nil {
		for _, r := range recipients {
			emails[mailaddress.Key(r.Address)] = true
		}
	}

	recipients, err := h.AddressList("Bcc")
	if err == nil {
		for _, r := range recipients {
			emails[mailaddress.Key(r.Address)] = true
		}

		hasBccHeader = true
	}

	return emails, hasBccHeader
}
