package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

// StoreSimulatedInboundSMS atomically records a user-requested simulation and callback.
func StoreSimulatedInboundSMS(ctx context.Context, environmentID string, message SMSMessage, job SMSCallbackJob) error {
	if environmentID == "" || job.EnvironmentID != environmentID || message.ID == "" || job.RecordID != message.ID || len(job.Events) != 1 || job.Events[0].Status != "received" || !validSMSCallbackJob(job) {
		return ErrInvalidSMSCallbackJob
	}
	params, _ := url.ParseQuery(job.Events[0].Body)
	if params.Get("From") != message.From || params.Get("To") != message.To || params.Get("Body") != message.Body || params.Get("AccountSid") != message.AccountSID {
		return ErrInvalidSMSCallbackJob
	}
	if strconv.Itoa(len(message.MediaURLs)) != params.Get("NumMedia") {
		return ErrInvalidSMSCallbackJob
	}
	declaredTypes := make([]string, len(message.MediaURLs))
	for i, mediaURL := range message.MediaURLs {
		index := strconv.Itoa(i)
		if params.Get("MediaUrl"+index) != mediaURL {
			return ErrInvalidSMSCallbackJob
		}
		declaredTypes[i] = params.Get("MediaContentType" + index)
	}
	encodedTypes, err := json.Marshal(declaredTypes)
	if err != nil {
		return ErrInvalidSMSCallbackJob
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if service.ID == "" || job.TokenID != service.ID || job.Events[0].Origin != SMSCallbackOriginService {
			return ErrEnvironmentNotFound
		}
	} else {
		principal, ok := websession.CurrentPrincipal(ctx)
		if !ok || job.TokenID != "" || (principal.Issuer == websession.OpenIssuer && job.Events[0].Origin != SMSCallbackOriginOpen) || (principal.Issuer == websession.LocalIssuer && job.Events[0].Origin != SMSCallbackOriginLocal) || (principal.Issuer != websession.OpenIssuer && principal.Issuer != websession.LocalIssuer) {
			return ErrEnvironmentNotFound
		}
	}
	created := time.Now()
	err = withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertSMS(ctx, tx, message.ID, message.From, message.To, message.Body, message.AccountSID, "", created.UnixMilli(), false, message.MediaURLs...); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE `+tenant("sms_mailbox")+` SET Direction = 'inbound', DeclaredMediaContentTypes = ? WHERE ID = ?`, string(encodedTypes), message.ID)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("unable to record SMS direction")
		}
		if err := insertSMSCallbackReport(ctx, tx, environmentID, message.ID, created); err != nil {
			return err
		}
		if err := insertSMSCallbackJob(ctx, tx, job, created); err != nil {
			return err
		}
		return addOwnership(ctx, tx, "sms", message.ID, environmentID, "")
	})
	if err == nil {
		// A manually authored simulation updates the inbox but must not create an OTP alert.
		scopedevents.Notify(environmentID)
	}
	return err
}
