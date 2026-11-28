// Package server is the HTTP daemon
package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/emailcallback"
	"github.com/coreydaley/messagepit/internal/entadmin"
	"github.com/coreydaley/messagepit/internal/entstore"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/oursms"
	"github.com/coreydaley/messagepit/internal/pop3"
	"github.com/coreydaley/messagepit/internal/postmark"
	"github.com/coreydaley/messagepit/internal/prometheus"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/snakeoil"
	"github.com/coreydaley/messagepit/internal/stats"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/coreydaley/messagepit/server/apiv1"
	"github.com/coreydaley/messagepit/server/handlers"
	"github.com/coreydaley/messagepit/server/webhook"
	"github.com/coreydaley/messagepit/server/websockets"
	"github.com/gorilla/mux"
	"github.com/lithammer/shortuuid/v4"
)

var (
	// htmlPreviewRouteRe matches the HTML preview path below the configured webroot.
	htmlPreviewRouteRe = regexp.MustCompile(`^view/[a-zA-Z0-9]+\.html$`)
	sessionManager     *websession.Manager
)

// InitSharedAuth prepares local accounts for shared access.
func InitSharedAuth(ctx context.Context) error {
	if config.OpenWorkspace {
		if _, err := serviceauth.OpenEnvironment(ctx, ""); err != nil {
			return fmt.Errorf("open workspace capture environment: %w", err)
		}
		sessionManager = websession.NewOpen(config.Webroot)
		return nil
	}
	if !config.SharedAuthEnabled() {
		sessionManager = nil
		return nil
	}
	err := storage.BootstrapLocalAdmin(ctx, config.LocalAdminUsername, config.LocalAdminPassword)
	config.LocalAdminPassword = ""
	if err != nil {
		return fmt.Errorf("local account setup: set MP_LOCAL_ADMIN_PASSWORD to at least 12 characters for the first start: %w", err)
	}
	manager, err := websession.NewLocalWithHTTP(config.LocalPublicURL, config.Webroot, storage.AuthenticateLocalUser, storage.LocalUserActive, config.AllowInsecureHTTP)
	if err != nil {
		return err
	}
	manager.SetTokenValidator(func(ctx context.Context, value string) (websession.ServicePrincipal, error) {
		token, err := storage.AuthenticateServiceToken(ctx, value)
		return websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}, err
	})
	manager.SetAuditHook(func(principal websession.Principal, action string) {
		writeAuditEvent(storage.AuditEvent{Issuer: principal.Issuer, Subject: principal.Subject, Action: action, Status: http.StatusOK})
	})
	sessionManager = manager
	return nil
}

// skipUIAuthKey is a private context key used to signal that UI basic-auth
// should be bypassed for a specific request. This avoids mutating the global
// auth.UICredentials pointer (which is a data race under concurrent load).
type contextKey int

const skipUIAuthKey contextKey = iota

// Listen will start the httpd
func Listen() {
	setCORSOrigins()

	isReady := &atomic.Value{}
	isReady.Store(false)
	stats.Track()

	websockets.MessageHub = websockets.NewHub()

	// wire storage notification callbacks to the server layer
	storage.BroadcastFunc = websockets.Broadcast
	storage.WebhookFunc = webhook.Send
	storage.BroadcastClientErrorFunc = websockets.BroadCastClientError

	// set allowed websocket origins from configuration
	// websockets.SetAllowedOrigins(AccessControlAllowWSOrigins)

	go websockets.MessageHub.Run()
	storage.StartScheduledEmailWorker()
	twilio.StartScopedCallbackWorker()
	twilio.StartScheduledSMSWorker()
	emailcallback.Start()

	go pop3.Run()

	r := apiRoutes()
	registerPWARoutes(r)

	// kubernetes probes
	r.HandleFunc(config.Webroot+"livez", handlers.HealthzHandler)
	r.HandleFunc(config.Webroot+"readyz", handlers.ReadyzHandler(isReady))

	// proxy handler for screenshots
	r.HandleFunc(config.Webroot+"proxy", middleWareFunc(handlers.ProxyHandler)).Methods("GET")

	// virtual filesystem for /dist/ & some individual files
	r.PathPrefix(config.Webroot + "dist/").Handler(middleWareFunc(embedController))
	r.PathPrefix(config.Webroot + "api/").Handler(middleWareFunc(embedController))
	r.Path(config.Webroot + "favicon.ico").Handler(middleWareFunc(embedController))
	r.Path(config.Webroot + "favicon.svg").Handler(middleWareFunc(embedController))
	r.Path(config.Webroot+"mim-logo.png").Handler(middleWareFunc(embedController)).Methods("GET", "HEAD")
	r.Path(config.Webroot + "messagepit.svg").Handler(middleWareFunc(embedController))
	r.Path(config.Webroot + "notification.png").Handler(middleWareFunc(embedController))

	// redirect to webroot if no trailing slash
	if config.Webroot != "/" {
		redirect := strings.TrimRight(config.Webroot, "/")
		r.HandleFunc(redirect, middleWareFunc(addSlashToWebroot)).Methods("GET")
	}

	// UI shortcut
	r.HandleFunc(config.Webroot+"view/latest", middleWareFunc(handlers.RedirectToLatestMessage)).Methods("GET")

	// frontend testing
	r.HandleFunc(config.Webroot+"view/{id}.html", middleWareFunc(apiv1.GetMessageHTML)).Methods("GET")
	r.HandleFunc(config.Webroot+"view/{id}.txt", middleWareFunc(apiv1.GetMessageText)).Methods("GET")

	// web UI via virtual index.html
	r.PathPrefix(config.Webroot + "view/").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "search").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "sms").Handler(middleWareFunc(index)).Methods("GET")
	r.PathPrefix(config.Webroot + "sms/view/").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "sms/search").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "webhooks").Handler(middleWareFunc(index)).Methods("GET")
	r.PathPrefix(config.Webroot + "webhooks/view/").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "webhooks/search").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "mailbox").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "groups").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "projects").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "workspace").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "settings").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "settings/projects").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "settings/accounts").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot + "settings/ai").Handler(middleWareFunc(index)).Methods("GET")
	r.Path(config.Webroot).Handler(middleWareFunc(index)).Methods("GET")

	if auth.UICredentials != nil {
		logger.Log().Info("[http] enabling basic authentication")
	}

	// Mark the application here as ready
	isReady.Store(true)

	var handler http.Handler = r
	if config.OpenWorkspace {
		handler = sessionManager.WrapOpen(handler)
	} else if sessionManager != nil {
		handler = sessionManager.Wrap(handler)
	}
	server := &http.Server{
		Addr:         config.HTTPListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      handler,
	}

	// add temporary self-signed certificates to get deleted afterwards
	for _, keyPair := range snakeoil.Certificates() {
		storage.AddTempFile(keyPair.Public)
		storage.AddTempFile(keyPair.Private)
	}

	if config.UITLSCert != "" && config.UITLSKey != "" {
		logger.Log().Infof("[http] starting on %s (TLS)", config.HTTPListen)
		logger.Log().Infof("[http] accessible via https://%s%s", logger.CleanHTTPIP(config.HTTPListen), config.Webroot)
		if err := server.ListenAndServeTLS(config.UITLSCert, config.UITLSKey); err != nil {
			storage.Close()
			logger.Log().Fatal(err)
		}

	} else {
		socketAddr, perm, isSocket := tools.UnixSocket(config.HTTPListen)

		if isSocket {
			if err := tools.PrepareSocket(socketAddr); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			// delete the Unix socket file on exit
			storage.AddTempFile(socketAddr)

			ln, err := net.Listen("unix", socketAddr)
			if err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			if err := os.Chmod(socketAddr, perm); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			logger.Log().Infof("[http] starting on %s", config.HTTPListen)

			if err := server.Serve(ln); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

		} else {
			logger.Log().Infof("[http] starting on %s", config.HTTPListen)
			logger.Log().Infof("[http] accessible via http://%s%s", logger.CleanHTTPIP(config.HTTPListen), config.Webroot)
			if err := server.ListenAndServe(); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}
		}
	}
}

// serveCapture runs a capture API over HTTP or HTTPS using the configured pair.
func serveCapture(server *http.Server, listener net.Listener) error {
	if config.CaptureTLSCert != "" {
		return server.ServeTLS(listener, config.CaptureTLSCert, config.CaptureTLSKey)
	}
	return server.Serve(listener)
}

func listenCapture(server *http.Server) error {
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	return serveCapture(server, listener)
}

// ListenTwilio starts the Twilio SMS ingest server on config.TwilioListen.
// It is a minimal HTTP server kept separate from the UI/API server so
// applications can point their SMS provider URL at a different address
// than the management UI.
func ListenTwilio() {
	if config.TwilioListen == "" {
		return
	}

	r := mux.NewRouter()
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages.json", twilio.CreateMessage).Methods("POST")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages.json", twilio.ListMessages).Methods("GET")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json", twilio.FetchMessage).Methods("GET")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json", twilio.UpdateMessage).Methods("POST")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json", twilio.DeleteMessage).Methods("DELETE")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Feedback.json", twilio.CreateMessageFeedback).Methods("POST")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media.json", twilio.ListMedia).Methods("GET")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media/{MediaSid}.json", twilio.FetchMedia).Methods("GET")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media/{MediaSid}.json", twilio.DeleteMedia).Methods("DELETE")
	r.HandleFunc("/2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media/{MediaSid}", twilio.FetchMediaContent).Methods("GET")

	server := &http.Server{
		Addr:         config.TwilioListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      r,
	}

	logger.Log().Infof("[twilio] starting on %s", config.TwilioListen)
	if err := listenCapture(server); err != nil {
		storage.Close()
		logger.Log().Fatal(err)
	}
}

// ListenOurSMS starts the observed-client SMS adapters in a project workspace.
func ListenOurSMS() {
	if config.OurSMSListen == "" || !config.WorkspaceEnabled() {
		return
	}

	r := mux.NewRouter()
	r.HandleFunc("/msgs/sms", oursms.CreateMessage).Methods("POST")
	r.HandleFunc("/msgs/mim", oursms.CreateMIMMessage).Methods("POST")
	server := &http.Server{
		Addr:         config.OurSMSListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      r,
	}
	logger.Log().Infof("[oursms] starting on %s", config.OurSMSListen)
	if err := listenCapture(server); err != nil {
		storage.Close()
		logger.Log().Fatal(err)
	}
}

func emailCaptureRoutes() *mux.Router {
	r := mux.NewRouter()
	r.HandleFunc("/v3/mail/send", sendgrid.CreateMessage).Methods("POST")
	r.HandleFunc("/v3/mail/batch", sendgrid.CreateMailBatch).Methods("POST")
	r.HandleFunc("/v3/mail/batch/{batch}", sendgrid.GetMailBatch).Methods("GET")
	r.HandleFunc("/v3/user/scheduled_sends", sendgrid.ListScheduledSends).Methods("GET")
	r.HandleFunc("/v3/user/scheduled_sends", sendgrid.CreateScheduledSend).Methods("POST")
	r.HandleFunc("/v3/user/scheduled_sends/{batch}", sendgrid.GetScheduledSend).Methods("GET")
	r.HandleFunc("/v3/user/scheduled_sends/{batch}", sendgrid.UpdateScheduledSend).Methods("PATCH")
	r.HandleFunc("/v3/user/scheduled_sends/{batch}", sendgrid.DeleteScheduledSend).Methods("DELETE")
	r.HandleFunc("/v3/{domain}/messages", mailgun.CreateMessage).Methods("POST")
	r.HandleFunc("/v3/{domain}/messages.mime", mailgun.CreateMIMEMessage).Methods("POST")
	r.HandleFunc("/v3/{domain}/events", mailgun.ListSourceEvents).Methods("GET")
	r.HandleFunc("/v3/domains/{domain}/messages/{storage_key}", mailgun.GetStoredSourceMessage).Methods("GET")
	r.HandleFunc("/v3/domains/{domain}/messages/{storage_key}", mailgun.CopyStoredSourceMessage).Methods("POST")
	r.HandleFunc("/email", postmark.CreateMessage).Methods("POST")
	r.HandleFunc("/email/batch", postmark.CreateBatch).Methods("POST")
	r.HandleFunc("/email/withTemplate", postmark.CreateTemplateMessage).Methods("POST")
	r.HandleFunc("/email/withTemplate/", postmark.CreateTemplateMessage).Methods("POST")
	r.HandleFunc("/email/batchWithTemplates", postmark.CreateTemplateBatch).Methods("POST")
	r.HandleFunc("/message-streams/{stream}/suppressions/dump", postmark.ListSuppressions).Methods("GET")
	r.HandleFunc("/message-streams/{stream}/suppressions", postmark.CreateSuppressions).Methods("POST")
	r.HandleFunc("/message-streams/{stream}/suppressions/delete", postmark.DeleteSuppressions).Methods("POST")
	r.HandleFunc("/message-streams", postmark.ListClientEmailStreams).Methods("GET")
	r.HandleFunc("/message-streams", postmark.CreateClientEmailStream).Methods("POST")
	r.HandleFunc("/message-streams/{stream}", postmark.GetClientEmailStream).Methods("GET")
	r.HandleFunc("/message-streams/{stream}", postmark.UpdateClientEmailStream).Methods("PATCH")
	r.HandleFunc("/message-streams/{stream}/archive", postmark.ArchiveClientEmailStream).Methods("POST")
	r.HandleFunc("/message-streams/{stream}/unarchive", postmark.UnarchiveClientEmailStream).Methods("POST")
	r.HandleFunc("/templates", postmark.ListClientTemplates).Methods("GET")
	r.HandleFunc("/templates", postmark.CreateClientTemplate).Methods("POST")
	r.HandleFunc("/templates/", postmark.CreateClientTemplate).Methods("POST")
	r.HandleFunc("/templates/validate", postmark.ValidateClientTemplate).Methods("POST")
	// Keep existing method behavior for reserved client endpoints; aliases with
	// these names must not accidentally turn validation or push into mutations.
	reservedTemplateMethod := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) }
	r.HandleFunc("/templates/validate", reservedTemplateMethod).Methods("PUT", "DELETE")
	r.HandleFunc("/templates/push", reservedTemplateMethod).Methods("PUT", "DELETE")
	r.HandleFunc("/templates/{template}", postmark.GetClientTemplate).Methods("GET")
	r.HandleFunc("/templates/{template}", postmark.UpdateClientTemplate).Methods("PUT")
	r.HandleFunc("/templates/{template}", postmark.DeleteClientTemplate).Methods("DELETE")
	r.HandleFunc("/messages/outbound", postmark.ListOutboundMessages).Methods("GET")
	r.HandleFunc("/messages/outbound/{messageid}/details", postmark.GetOutboundMessageDetails).Methods("GET")
	r.HandleFunc("/messages/outbound/{messageid}/dump", postmark.GetOutboundMessageDump).Methods("GET")
	return r
}

// ListenSendGrid starts the email API capture listener on config.SendGridListen.
func ListenSendGrid() {
	if config.SendGridListen == "" {
		return
	}

	server := &http.Server{
		Addr:         config.SendGridListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      emailCaptureRoutes(),
	}

	logger.Log().Infof("[sendgrid] starting on %s", config.SendGridListen)
	if err := listenCapture(server); err != nil {
		storage.Close()
		logger.Log().Fatal(err)
	}
}

// ListenWebhookCapture starts the HTTP webhook capture server on config.WebhookCaptureListen.
// It accepts requests on any path and method, storing each as a WebhookRequest.
func ListenWebhookCapture() {
	if config.WebhookCaptureListen == "" {
		return
	}

	smux := http.NewServeMux()
	smux.HandleFunc("/", webhookd.CaptureHandler)

	server := &http.Server{
		Addr:         config.WebhookCaptureListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      smux,
	}

	logger.Log().Infof("[webhookd] starting on %s", config.WebhookCaptureListen)
	if err := listenCapture(server); err != nil {
		storage.Close()
		logger.Log().Fatal(err)
	}
}

// ListenEntAdmin starts the Studio enterprise admin twin (opt-in).
func ListenEntAdmin() {
	if config.EntAdminListen == "" {
		return
	}

	st := entstore.NewState()
	var db *entstore.DB
	if config.EntAdminDB != "" {
		var err error
		db, err = entstore.Open(config.EntAdminDB)
		if err != nil {
			logger.Log().Fatalf("[entadmin] open db: %v", err)
		}
		if err := db.Hydrate(st); err != nil {
			logger.Log().Fatalf("[entadmin] hydrate: %v", err)
		}
	}

	h := &entadmin.Handler{State: st, DB: db, AdminToken: config.EntAdminAPIKey}
	smux := http.NewServeMux()
	h.Mount(smux, "/v1/admin")

	server := &http.Server{
		Addr:         config.EntAdminListen,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		Handler:      smux,
	}

	logger.Log().Infof("[entadmin] starting on %s (db=%q)", config.EntAdminListen, config.EntAdminDB)
	if err := listenCapture(server); err != nil {
		if db != nil {
			_ = db.Close()
		}
		storage.Close()
		logger.Log().Fatal(err)
	}
}

func apiRoutes() *mux.Router {
	r := mux.NewRouter()

	// API V1
	r.HandleFunc(config.Webroot+"api/v1/me", middleWareFunc(apiv1.CurrentUser)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/ai/providers", middleWareFunc(auditMutation("ai.providers", apiv1.AIProviderSettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/local-users", middleWareFunc(auditMutation("local_users", apiv1.LocalUsers))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/local-users/{username}", middleWareFunc(auditMutation("local_user", apiv1.DisableLocalUser))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/local-users/{username}/password", middleWareFunc(auditMutation("local_user_password", apiv1.ResetLocalPassword))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/local-password", middleWareFunc(auditMutation("local_password", apiv1.LocalPassword))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/groups", middleWareFunc(auditMutation("groups", apiv1.Groups))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/groups/{id}", middleWareFunc(auditMutation("group", apiv1.DeleteGroup))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/groups/{id}/members", middleWareFunc(auditMutation("group.members", apiv1.GroupMembers))).Methods("GET", "POST", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/groups/{id}/projects", middleWareFunc(auditMutation("group.projects", apiv1.GroupProjects))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/projects/{id}", middleWareFunc(apiv1.ProjectDetails)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/projects/{id}/environments", middleWareFunc(auditMutation("project.environments", apiv1.ProjectEnvironments))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/projects/{id}/members", middleWareFunc(auditMutation("project.members", apiv1.ProjectMembers))).Methods("GET", "POST", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/sms/incoming", middleWareFunc(auditMutation("environment.sms_incoming", apiv1.EnvironmentSimulatedInboundSMS))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/sms/{record}/body", middleWareFunc(auditMutation("environment.sms_body", apiv1.RedactEnvironmentSMS))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:sms}/{record}/simulate-status", middleWareFunc(auditMutation("environment.sms_status_simulation", apiv1.EnvironmentSimulatedSMSStatus))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/webhook-replay-settings", middleWareFunc(auditMutation("environment.webhook_replay_settings", apiv1.WebhookReplaySettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/incoming-email-receiver-settings", middleWareFunc(auditMutation("environment.incoming_email_receiver_settings", apiv1.IncomingEmailReceiverSettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/incoming-sms-receiver-settings", middleWareFunc(auditMutation("environment.incoming_sms_receiver_settings", apiv1.IncomingSMSReceiverSettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/sms-status-receiver-settings", middleWareFunc(auditMutation("environment.sms_status_receiver_settings", apiv1.SMSStatusReceiverSettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/sms-queue-settings", middleWareFunc(auditMutation("environment.sms_queue_settings", apiv1.SMSQueueSettings))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-event-receiver-settings", middleWareFunc(auditMutation("environment.email_event_receiver_settings", apiv1.EmailEventReceiverSettings))).Methods("GET", "PUT")
	// Registered before {record} so "facets" is never read as a capture ID.
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}/facets", middleWareFunc(apiv1.EnvironmentCaptureFacets)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}", middleWareFunc(apiv1.EnvironmentMessages)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}/{record}", middleWareFunc(apiv1.EnvironmentMessage)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}/{record}", middleWareFunc(auditMutation("environment.record", apiv1.DeleteEnvironmentMessage))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/messages/{record}/tags", middleWareFunc(auditMutation("environment.email_tags", apiv1.EnvironmentEmailTag))).Methods("POST", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/messages-by-tag", middleWareFunc(apiv1.EnvironmentTaggedEmails)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms}/{record}/otp", middleWareFunc(apiv1.EnvironmentVerificationCode)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms}/{record}/simulation", middleWareFunc(apiv1.EnvironmentSimulation)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:sms}/{record}/callback", middleWareFunc(apiv1.EnvironmentSMSCallbackReport)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/callback", middleWareFunc(apiv1.EnvironmentEmailCallbackActivity)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/copies", middleWareFunc(auditMutation("environment.email_copy", apiv1.EnvironmentCopyEmail))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/incoming", middleWareFunc(auditMutation("environment.email_incoming", apiv1.EnvironmentSimulatedIncomingEmail))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/simulate-events", middleWareFunc(auditMutation("environment.email_event_simulation", apiv1.EnvironmentSimulatedEmailEvents))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/assert-json", middleWareFunc(apiv1.EnvironmentWebhookJSONAssertion)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/assert-schema", middleWareFunc(apiv1.EnvironmentWebhookSchemaAssertion)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/assert-header", middleWareFunc(apiv1.EnvironmentWebhookHeaderAssertion)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/assert-hmac", middleWareFunc(apiv1.EnvironmentWebhookHMACAssertion)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/replay", middleWareFunc(auditMutation("environment.webhook_replay", apiv1.EnvironmentWebhookReplay))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/tokens", middleWareFunc(auditMutation("environment.tokens", apiv1.EnvironmentTokens))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/tokens/{token}", middleWareFunc(auditMutation("environment.token", apiv1.RevokeEnvironmentToken))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/ai", middleWareFunc(apiv1.EnvironmentAIStatus)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/retention", middleWareFunc(auditMutation("environment.retention", apiv1.EnvironmentRetention))).Methods("GET", "PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/mock-rules", middleWareFunc(auditMutation("environment.mock_rules", apiv1.EnvironmentHTTPMocks))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/mock-rules/fixture", middleWareFunc(auditMutation("environment.mock_fixture", apiv1.EnvironmentHTTPMockFixture))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/mock-rules/{rule}", middleWareFunc(auditMutation("environment.mock_rule", apiv1.UpdateEnvironmentHTTPMock))).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/mock-rules/{rule}", middleWareFunc(auditMutation("environment.mock_rule", apiv1.DeleteEnvironmentHTTPMock))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-suppressions", middleWareFunc(auditMutation("environment.email_suppressions", apiv1.EnvironmentEmailSuppressions))).Methods("GET", "POST", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-streams", middleWareFunc(auditMutation("environment.email_streams", apiv1.EnvironmentEmailStreams))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-streams/{stream}", middleWareFunc(auditMutation("environment.email_streams", apiv1.UpdateEnvironmentEmailStream))).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates", middleWareFunc(auditMutation("environment.email_templates", apiv1.EnvironmentEmailTemplates))).Methods("GET", "POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates/preview", middleWareFunc(apiv1.EnvironmentEmailTemplateDraftPreview)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-address-check", middleWareFunc(apiv1.EnvironmentEmailAddressCheck)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates/{template}", middleWareFunc(auditMutation("environment.email_template", apiv1.EnvironmentEmailTemplate))).Methods("GET", "PUT", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates/{template}/revisions", middleWareFunc(apiv1.EnvironmentEmailTemplateRevisions)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates/{template}/revisions/{revision}", middleWareFunc(apiv1.EnvironmentEmailTemplateRevisions)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/email-templates/{template}/preview", middleWareFunc(apiv1.EnvironmentEmailTemplatePreview)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/scheduled-emails", middleWareFunc(apiv1.EnvironmentScheduledEmails)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/scheduled-emails/{scheduled}", middleWareFunc(auditMutation("environment.scheduled_email", apiv1.CancelEnvironmentScheduledEmail))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/scheduled-email-batches/{batch}", middleWareFunc(auditMutation("environment.scheduled_email_batch", apiv1.UpdateEnvironmentScheduledEmailBatch))).Methods("PATCH")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/correlations/{correlation}", middleWareFunc(apiv1.EnvironmentCorrelation)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/correlations/{correlation}/observations", middleWareFunc(apiv1.EnvironmentCorrelationObservation)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/correlations/{correlation}/observations/{observation}", middleWareFunc(apiv1.EnvironmentCorrelationObservation)).Methods("GET", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/correlations/{correlation}/timeline", middleWareFunc(apiv1.EnvironmentCorrelationTimeline)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/correlations/{correlation}/otp", middleWareFunc(apiv1.EnvironmentCorrelationCode)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/search", middleWareFunc(apiv1.EnvironmentSearch)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/events", middleWareFunc(apiv1.EnvironmentEvents)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/otp-notifications", middleWareFunc(apiv1.EnvironmentOTPPush)).Methods("GET", "POST", "DELETE")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}/{record}/summary", middleWareFunc(auditMutation("environment.ai_summary", apiv1.EnvironmentSummary))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages|sms|webhooks}/{record}/test-ideas", middleWareFunc(auditMutation("environment.ai_test_ideas", apiv1.EnvironmentTestIdeas))).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/audit", middleWareFunc(apiv1.AuditEvents)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/raw", middleWareFunc(apiv1.EnvironmentMessageRaw)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/headers", middleWareFunc(apiv1.EnvironmentMessageHeaders)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/links", middleWareFunc(apiv1.EnvironmentEmailLinks)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/image-alternatives", middleWareFunc(apiv1.EnvironmentEmailImageAlternatives)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/html-check", middleWareFunc(apiv1.EnvironmentHTMLCheck)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/part/{partID}/preview", middleWareFunc(apiv1.EnvironmentCIDImage)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:messages}/{record}/part/{partID}", middleWareFunc(apiv1.EnvironmentAttachment)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/environments/{env}/{kind:webhooks}/{record}/body", middleWareFunc(apiv1.EnvironmentWebhookBody)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/messages", middleWareFunc(apiv1.GetMessages)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/scheduled-emails", middleWareFunc(apiv1.StandaloneScheduledEmails)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/email-address-check", middleWareFunc(apiv1.StandaloneEmailAddressCheck)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/scheduled-emails/{scheduled}", middleWareFunc(auditMutation("scheduled_email", apiv1.CancelStandaloneScheduledEmail))).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/scheduled-email-batches/{batch}", middleWareFunc(auditMutation("scheduled_email_batch", apiv1.UpdateStandaloneScheduledEmailBatch))).Methods("PATCH")
	r.HandleFunc(config.Webroot+"api/v1/messages", middleWareFunc(apiv1.SetReadStatus)).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/messages", middleWareFunc(apiv1.DeleteMessages)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/search", middleWareFunc(apiv1.Search)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/search", middleWareFunc(apiv1.DeleteSearch)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/send", sendAPIAuthMiddleware(apiv1.SendMessageHandler)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/tags", middleWareFunc(apiv1.GetAllTags)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/tags", middleWareFunc(apiv1.SetMessageTags)).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/tags/{tag}", middleWareFunc(apiv1.RenameTag)).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/tags/{tag}", middleWareFunc(apiv1.DeleteTag)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/part/{partID}", middleWareFunc(apiv1.DownloadAttachment)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/part/{partID}/thumb", middleWareFunc(apiv1.Thumbnail)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/headers", middleWareFunc(apiv1.GetHeaders)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/raw", middleWareFunc(apiv1.DownloadRaw)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/release", middleWareFunc(apiv1.ReleaseMessage)).Methods("POST")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/html-check", middleWareFunc(apiv1.HTMLCheck)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/link-check", middleWareFunc(apiv1.LinkCheck)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/message/{id}/image-alternatives", middleWareFunc(apiv1.EmailImageAlternatives)).Methods("GET")
	if config.EnableSpamAssassin != "" {
		r.HandleFunc(config.Webroot+"api/v1/message/{id}/sa-check", middleWareFunc(apiv1.SpamAssassinCheck)).Methods("GET")
	}
	r.HandleFunc(config.Webroot+"api/v1/message/{id}", middleWareFunc(apiv1.GetMessage)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/info", middleWareFunc(apiv1.AppInfo)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/webui", middleWareFunc(apiv1.WebUIConfig)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/swagger.json", middleWareFunc(swaggerBasePath)).Methods("GET")

	// Chaos
	r.HandleFunc(config.Webroot+"api/v1/chaos", middleWareFunc(apiv1.GetChaos)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/chaos", middleWareFunc(apiv1.SetChaos)).Methods("PUT")

	// Prometheus metrics (if enabled and using existing server)
	if prometheus.GetMode() == "integrated" {
		r.HandleFunc(config.Webroot+"metrics", middleWareFunc(func(w http.ResponseWriter, r *http.Request) {
			prometheus.GetHandler().ServeHTTP(w, r)
		})).Methods("GET")
	}

	// MessagePit SMS API
	r.HandleFunc(config.Webroot+"api/v1/sms/search", middleWareFunc(apiv1.SearchSMSMessages)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/sms/messages", middleWareFunc(apiv1.GetSMSMessages)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/sms/messages", middleWareFunc(apiv1.DeleteAllSMS)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/sms/message/{id}", middleWareFunc(apiv1.GetSMSMessage)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/sms/message/{id}", middleWareFunc(apiv1.DeleteSMSMessage)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/sms/message/{id}/read", middleWareFunc(apiv1.MarkSMSRead)).Methods("PUT")
	r.HandleFunc(config.Webroot+"api/v1/sms/message/{id}/body", middleWareFunc(auditMutation("sms_body", apiv1.RedactStandaloneSMS))).Methods("DELETE")

	// MessagePit Webhook API
	r.HandleFunc(config.Webroot+"api/v1/webhooks/search", middleWareFunc(apiv1.SearchWebhookRequests)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/webhooks", middleWareFunc(apiv1.GetWebhooks)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/webhooks", middleWareFunc(apiv1.DeleteAllWebhooks)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/webhook/{id}", middleWareFunc(apiv1.GetWebhook)).Methods("GET")
	r.HandleFunc(config.Webroot+"api/v1/webhook/{id}", middleWareFunc(apiv1.DeleteWebhook)).Methods("DELETE")
	r.HandleFunc(config.Webroot+"api/v1/webhook/{id}/body", middleWareFunc(apiv1.GetWebhookBody)).Methods("GET")

	// web UI websocket
	r.HandleFunc(config.Webroot+"api/events", middleWareFunc(apiWebsocket)).Methods("GET")

	// return blank 200 response for OPTIONS requests for CORS
	r.PathPrefix(config.Webroot + "api/v1/").Handler(middleWareFunc(apiv1.GetOptions)).Methods("OPTIONS")

	return r
}

// BasicAuthResponse returns an basic auth response to the browser
func basicAuthResponse(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Login"`)
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte("Unauthorized.\n"))
}

// sendAPIAuthMiddleware handles authentication specifically for the send API endpoint.
// It can use dedicated send API authentication or accept any credentials based on configuration.
// It communicates skip-UI-auth intent via request context rather than mutating the global
// auth.UICredentials pointer, which would be a data race under concurrent load.
func sendAPIAuthMiddleware(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// If send API auth accept any is enabled, bypass all authentication.
		if config.SendAPIAuthAcceptAny {
			ctx := context.WithValue(r.Context(), skipUIAuthKey, true)
			middleWareFunc(fn)(w, r.WithContext(ctx))
			return
		}

		// If Send API credentials are configured, only accept those credentials.
		if auth.SendAPICredentials != nil {
			user, pass, ok := r.BasicAuth()

			if !ok {
				basicAuthResponse(w)
				return
			}

			if !auth.SendAPICredentials.Match(user, pass) {
				basicAuthResponse(w)
				return
			}

			// Valid Send API credentials — bypass UI auth via context flag.
			ctx := context.WithValue(r.Context(), skipUIAuthKey, true)
			middleWareFunc(fn)(w, r.WithContext(ctx))
			return
		}

		// No Send API credentials configured — fall back to UI auth.
		middleWareFunc(fn)(w, r)
	}
}

type gzipResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (w gzipResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}

// MiddleWareFunc http middleware adds optional basic authentication
// and gzip compression.
func middleWareFunc(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")

		// generate a new random nonce on every request
		randomNonce := shortuuid.New()
		// header used to pass nonce through to function
		r.Header.Set("mp-nonce", randomNonce)

		// Prevent JavaScript XSS by adding a nonce for script-src
		cspHeader := strings.Replace(
			config.ContentSecurityPolicy,
			"script-src 'self';",
			fmt.Sprintf("script-src 'nonce-%s';", randomNonce),
			1,
		)

		w.Header().Set("Content-Security-Policy", cspHeader)

		previewPath := strings.TrimPrefix(r.RequestURI, config.Webroot)
		if strings.HasPrefix(r.RequestURI, config.Webroot+"api/") ||
			(strings.HasPrefix(r.RequestURI, config.Webroot) && htmlPreviewRouteRe.MatchString(previewPath)) {
			if allowed := corsOriginAccessControl(r); !allowed {
				http.Error(w, "Blocked due to CORS violation", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, PUT, PATCH, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "*")
		}

		// Check basic authentication headers if configured.
		// OPTIONS requests are skipped if CORS is enabled, since browsers omit credentials for preflight checks.
		// skipUIAuthKey in the request context allows sendAPIAuthMiddleware to bypass UI auth
		// for a specific request without touching the global auth.UICredentials pointer.
		skipUIAuth, _ := r.Context().Value(skipUIAuthKey).(bool)
		isCORSOptionsRequest := AccessControlAllowOrigin != "" && r.Method == http.MethodOptions
		if !skipUIAuth && !isCORSOptionsRequest && auth.UICredentials != nil {
			user, pass, ok := r.BasicAuth()

			if !ok {
				basicAuthResponse(w)
				return
			}

			if !auth.UICredentials.Match(user, pass) {
				basicAuthResponse(w)
				return
			}
		}

		// WebSocket upgrade requests must not be wrapped in a gzip writer:
		// gzipResponseWriter does not implement http.Hijacker, which the
		// WebSocket library requires to take over the raw TCP connection.
		isWebSocketUpgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if isWebSocketUpgrade || config.DisableHTTPCompression || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			fn(w, r)
			return
		}

		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer func() { _ = gz.Close() }()
		gzr := gzipResponseWriter{Writer: gz, ResponseWriter: w}
		fn(gzr, r)
	}
}

// Redirect to webroot
func addSlashToWebroot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, config.Webroot, http.StatusFound)
}

// Websocket to broadcast changes.
// Authentication and CORS are handled by middleWareFunc before this is reached.
func apiWebsocket(w http.ResponseWriter, r *http.Request) {
	websockets.ServeWs(websockets.MessageHub, w, r, websession.Lifetime(r.Context()))
	storage.BroadcastMailboxStats()
}

// Wrapper to artificially inject a basePath to the swagger.json if a webroot has been specified
func swaggerBasePath(w http.ResponseWriter, _ *http.Request) {
	f, err := distFS.ReadFile("ui/api/v1/swagger.json")
	if err != nil {
		panic(err)
	}

	if config.Webroot != "/" {
		// artificially inject a path at the start
		replacement := fmt.Sprintf("{\n  \"basePath\": \"%s\",", strings.TrimRight(config.Webroot, "/"))

		f = bytes.Replace(f, []byte("{"), []byte(replacement), 1)
	}

	w.Header().Add("Content-Type", "application/json")
	_, _ = w.Write(f)
}

// Just returns the default HTML template
func index(w http.ResponseWriter, r *http.Request) {

	var h = `<!DOCTYPE html>
<html lang="en" class="h-full">

<head>
	<meta charset="utf-8">
	<meta name="viewport" content="width=device-width,initial-scale=1.0">
	<meta name="referrer" content="no-referrer">
	<meta name="robots" content="noindex, nofollow, noarchive">
	<meta name="theme-color" content="#f5f7f6">
	<link rel="shortcut icon" href="{{ .Webroot }}favicon.ico?{{ .AssetRevision }}">
	<link rel="icon" href="{{ .Webroot }}favicon.svg?{{ .AssetRevision }}" type="image/svg+xml">
	<link rel="manifest" href="{{ .Webroot }}manifest.webmanifest">
	<link rel="apple-touch-icon" href="{{ .Webroot }}pwa-icon-192.png?{{ .AssetRevision }}">
	<script src="{{ .Webroot }}theme.js?{{ .AssetRevision }}" nonce="{{ .Nonce }}"></script>
	<title>MIM DevLab</title>
	<link rel=stylesheet href="{{ .Webroot }}dist/app.css?{{ .AssetRevision }}">
</head>

<body class="h-full">
	<div class="flex h-full w-full flex-col" id="app" data-webroot="{{ .Webroot }}" data-version="{{ .Version }}" data-asset-revision="{{ .AssetRevision }}" data-shared-auth="{{ .SharedAuthEnabled }}" data-local-auth="{{ .LocalAuth }}" data-open-workspace="{{ .OpenWorkspace }}" data-mailbox-access="{{ .MailboxAccess }}">
		<noscript class="absolute start-1/2 top-1/2 max-w-sm -translate-x-1/2 -translate-y-1/2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-center text-sm text-amber-900 dark:text-amber-100">
			You need a browser with JavaScript enabled to use MIM DevLab
		</noscript>
	</div>

	<script src="{{ .Webroot }}dist/app.js?{{ .AssetRevision }}" nonce="{{ .Nonce }}"></script>
</body>

</html>`

	t, err := template.New("index").Parse(h)
	if err != nil {
		panic(err)
	}

	data := struct {
		Webroot           string
		Version           string
		AssetRevision     string
		Nonce             string
		SharedAuthEnabled bool
		LocalAuth         bool
		OpenWorkspace     bool
		MailboxAccess     bool
	}{
		Webroot:           config.Webroot,
		Version:           config.Version,
		AssetRevision:     uiAssetRevision,
		Nonce:             r.Header.Get("mp-nonce"),
		SharedAuthEnabled: config.WorkspaceEnabled(),
		LocalAuth:         config.LocalAuth,
		OpenWorkspace:     config.OpenWorkspace,
		MailboxAccess:     !config.LocalAuth,
	}
	if principal, ok := websession.CurrentPrincipal(r.Context()); ok {
		data.MailboxAccess = principal.Admin
	}

	buff := new(bytes.Buffer)

	err = t.Execute(buff, data)
	if err != nil {
		panic(err)
	}

	w.Header().Add("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buff.Bytes())
}
