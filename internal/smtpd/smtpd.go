// Package smtpd implements a basic SMTP server.
//
// This is a modified version of https://github.com/mhale/smtpd to
// add support for unix sockets and MessagePit Chaos.
package smtpd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/smtpd/chaos"
)

// Quoted mailbox parts may contain angle brackets; unquoted brackets end the path.
const smtpMailboxPart = `(?:"(?:[^"\\\v]|\\[^\v])*"|[^<>\v])`

var (
	// Debug `true` enables verbose logging.
	Debug      = false
	rcptToRE   = regexp.MustCompile(`(?i)^TO: ?<(` + smtpMailboxPart + `+)>( |$)(.*)?`)
	mailFromRE = regexp.MustCompile(`(?i)^FROM: ?<(` + smtpMailboxPart + `*)>( |$)(.*)?`) // Delivery Status Notifications are sent with "MAIL FROM:<>"

	errCommandLineTooLong  = errors.New("500 5.5.2 Command line too long")
	errAuthInvalidEncoding = errors.New("501 5.5.2 Syntax error (unable to decode)")
	errDataDrainLimit      = errors.New("oversized SMTP DATA drain limit reached")
)

const (
	maxCommandLineBytes   = 16 << 10
	maxDataDrainBytes     = 1 << 20
	maxDataDrainDuration  = 15 * time.Second
	dataDrainReplyTimeout = 2 * time.Second
)

// Handler function called upon successful receipt of an email.
// Results in a "250 2.0.0 Ok: queued" response.
type Handler func(remoteAddr net.Addr, from string, to []string, data []byte) error

// MsgIDHandler function called upon successful receipt of an email. Returns a message ID.
// Results in a "250 2.0.0 Ok: queued as <message-id>" response.
type MsgIDHandler func(remoteAddr net.Addr, from string, to []string, data []byte, username *string) (string, error)

// HandlerRcpt function called on RCPT. Return accept status.
type HandlerRcpt func(remoteAddr net.Addr, from string, to string) bool

// AuthHandler function called when a login attempt is performed. Returns true if credentials are correct.
type AuthHandler func(remoteAddr net.Addr, mechanism string, username []byte, password []byte, shared []byte) (bool, error)

// ErrServerClosed is the default message when a server closes a connection
var ErrServerClosed = errors.New("Server has been closed")

// ListenAndServe listens on the TCP network address addr
// and then calls Serve with handler to handle requests
// on incoming connections.
func ListenAndServe(addr string, handler Handler, appName string, hostname string) error {
	srv := &Server{Addr: addr, Handler: handler, AppName: appName, Hostname: hostname}
	return srv.ListenAndServe()
}

// ListenAndServeTLS listens on the TCP network address addr
// and then calls Serve with handler to handle requests
// on incoming connections. Connections may be upgraded to TLS if the client requests it.
func ListenAndServeTLS(addr string, certFile string, keyFile string, handler Handler, appName string, hostname string) error {
	srv := &Server{Addr: addr, Handler: handler, AppName: appName, Hostname: hostname}
	err := srv.ConfigureTLS(certFile, keyFile)
	if err != nil {
		return err
	}
	return srv.ListenAndServe()
}

type maxSizeExceededError struct {
	limit int
}

func maxSizeExceeded(limit int) maxSizeExceededError {
	return maxSizeExceededError{limit}
}

// Error uses the RFC 5321 response message in preference to RFC 1870.
// RFC 3463 defines enhanced status code x.3.4 as "Message too big for system".
func (err maxSizeExceededError) Error() string {
	return fmt.Sprintf("552 5.3.4 Requested mail action aborted: exceeded storage allocation (%d)", err.limit)
}

// LogFunc is a function capable of logging the client-server communication.
type LogFunc func(remoteIP, verb, line string)

// Server is an SMTP server.
type Server struct {
	Addr                     string // TCP address to listen on, defaults to ":25" (all addresses, port 25) if empty
	AppName                  string
	AuthHandler              AuthHandler
	AuthIdentity             func([]byte) string // Optional safe username retained after successful authentication.
	AuthMechs                map[string]bool     // Override list of allowed authentication mechanisms. Currently supported: LOGIN, PLAIN, CRAM-MD5. Enabling LOGIN and PLAIN will reduce RFC 4954 compliance.
	AuthRequired             bool                // Require authentication for every command except AUTH, EHLO, HELO, NOOP, RSET or QUIT as per RFC 4954. Ignored if AuthHandler is not configured.
	DisableReverseDNS        bool                // Disable reverse DNS lookups, enforces "unknown" hostname
	Handler                  Handler
	HandlerRcpt              HandlerRcpt
	Hostname                 string
	LogRead                  LogFunc
	LogWrite                 LogFunc
	MaxSize                  int // Maximum message size allowed, in bytes
	MaxRecipients            int // Maximum number of recipients, defaults to 100.
	MsgIDHandler             MsgIDHandler
	IgnoreRejectedRecipients bool // Accept emails to rejected recipients with 2xx response but silently drop them
	Timeout                  time.Duration
	TLSConfig                *tls.Config
	TLSListener              bool        // Listen for incoming TLS connections only (not recommended as it may reduce compatibility). Ignored if TLS is not configured.
	TLSRequired              bool        // Require TLS for every command except NOOP, EHLO, STARTTLS, or QUIT as per RFC 3207. Ignored if TLS is not configured.
	Protocol                 string      // Default tcp, supports unix
	SocketPerm               fs.FileMode // if using Unix socket, socket permissions

	inShutdown   int32 // server was closed or shutdown
	openSessions int32 // count of open sessions
	mu           sync.Mutex
	shutdownChan chan struct{} // let the sessions know we are shutting down

	XClientAllowed []string // List of XCLIENT allowed IP addresses
}

// ConfigureTLS creates a TLS configuration from certificate and key files.
func (srv *Server) ConfigureTLS(certFile string, keyFile string) error {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}
	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}} // #nosec
	return nil
}

// // ConfigureTLSWithPassphrase creates a TLS configuration from a certificate,
// // an encrypted key file and the associated passphrase:
// func (srv *Server) ConfigureTLSWithPassphrase(
// 	certFile string,
// 	keyFile string,
// 	passphrase string,
// ) error {
// 	certPEMBlock, err := os.ReadFile(certFile)
// 	if err != nil {
// 		return err
// 	}
// 	keyPEMBlock, err := os.ReadFile(keyFile)
// 	if err != nil {
// 		return err
// 	}
// 	keyDERBlock, _ := pem.Decode(keyPEMBlock)
// 	keyPEMDecrypted, err := x509.DecryptPEMBlock(keyDERBlock, []byte(passphrase))
// 	if err != nil {
// 		return err
// 	}
// 	var pemBlock pem.Block
// 	pemBlock.Type = keyDERBlock.Type
// 	pemBlock.Bytes = keyPEMDecrypted
// 	keyPEMBlock = pem.EncodeToMemory(&pemBlock)
// 	cert, err := tls.X509KeyPair(certPEMBlock, keyPEMBlock)
// 	if err != nil {
// 		return err
// 	}
// 	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
// 	return nil
// }

// ListenAndServe listens on the either a TCP network address srv.Addr or
// alternatively a Unix socket. and then calls Serve to handle requests on
// incoming connections. If srv.Addr is blank, ":25" is used.
func (srv *Server) ListenAndServe() error {
	if atomic.LoadInt32(&srv.inShutdown) != 0 {
		return ErrServerClosed
	}

	if srv.Addr == "" {
		srv.Addr = ":25"
	}
	if srv.AppName == "" {
		srv.AppName = "smtpd"
	}
	if srv.Hostname == "" {
		srv.Hostname, _ = os.Hostname()
	}
	if srv.Timeout == 0 {
		srv.Timeout = 5 * time.Minute
	}
	if srv.Protocol == "" {
		srv.Protocol = "tcp"
	}

	var ln net.Listener
	var err error

	// If TLSListener is enabled, listen for TLS connections only.
	if srv.TLSConfig != nil && srv.TLSListener {
		ln, err = tls.Listen(srv.Protocol, srv.Addr, srv.TLSConfig)
	} else {
		ln, err = net.Listen(srv.Protocol, srv.Addr)
	}

	if err != nil {
		return err
	}

	if srv.Protocol == "unix" {
		// set permissions
		if err := os.Chmod(srv.Addr, srv.SocketPerm); err != nil {
			return err
		}
	}

	return srv.Serve(ln)
}

// Serve creates a new SMTP session after a network connection is established.
func (srv *Server) Serve(ln net.Listener) error {
	if atomic.LoadInt32(&srv.inShutdown) != 0 {
		return ErrServerClosed
	}

	defer func() { _ = ln.Close() }()

	for {
		// if we are shutting down, don't accept new connections
		select {
		case <-srv.getShutdownChan():
			return ErrServerClosed
		default:
		}

		conn, err := ln.Accept()
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			return err
		}

		session := srv.newSession(conn)
		atomic.AddInt32(&srv.openSessions, 1)
		go session.serve()
	}
}

type session struct {
	srv            *Server
	conn           net.Conn
	br             *bufio.Reader
	bw             *bufio.Writer
	remoteIP       string // Remote IP address
	remoteHost     string // Remote hostname according to reverse DNS lookup
	peerIP         string // Original socket peer address, independent of XCLIENT
	peerHost       string // Original socket peer hostname, independent of XCLIENT
	remoteName     string // Remote hostname as supplied with EHLO
	xClient        string // Information string as supplied with XCLIENT
	xClientADDR    string // Information string as supplied with XCLIENT ADDR
	xClientNAME    string // Information string as supplied with XCLIENT NAME
	xClientTrust   bool   // Trust XCLIENT from current IP address
	tls            bool
	authenticated  bool
	authInProgress bool
	lineHasExtraCR bool    // the last line contained CR in addition to its terminator
	username       *string // username, nil if not authenticated
}

// A STARTTLS read may already contain TLS bytes after the SMTP command.
// Keep the buffered reader as the connection's input through the TLS session.
type smtpBufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *smtpBufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// Create new session from connection.
func (srv *Server) newSession(conn net.Conn) (s *session) {
	s = &session{
		srv:  srv,
		conn: conn,
		br:   bufio.NewReader(conn),
		bw:   bufio.NewWriter(conn),
	}

	// Get remote end info for the Received header.
	s.remoteIP, _, _ = net.SplitHostPort(s.conn.RemoteAddr().String())
	if s.remoteIP == "" {
		s.remoteIP = "127.0.0.1"
	}
	if !s.srv.DisableReverseDNS {
		names, err := net.LookupAddr(s.remoteIP)
		if err == nil && len(names) > 0 {
			s.remoteHost = names[0]
		} else {
			s.remoteHost = "unknown"
		}
	} else {
		s.remoteHost = "unknown"
	}
	s.peerIP, s.peerHost = s.remoteIP, s.remoteHost

	// Set tls = true if TLS is already in use.
	_, s.tls = s.conn.(*tls.Conn)

	for _, checkIP := range srv.XClientAllowed {
		if s.remoteIP == checkIP {
			s.xClientTrust = true
		}
	}
	return
}

func (srv *Server) getShutdownChan() <-chan struct{} {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.shutdownChan == nil {
		srv.shutdownChan = make(chan struct{})
	}

	return srv.shutdownChan
}

func (srv *Server) closeShutdownChan() {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.shutdownChan == nil {
		srv.shutdownChan = make(chan struct{})
	}

	select {
	case <-srv.shutdownChan:
	default:
		close(srv.shutdownChan)
	}
}

// Close - closes the connection without waiting
func (srv *Server) Close() error {
	atomic.StoreInt32(&srv.inShutdown, 1)
	srv.closeShutdownChan()
	return nil
}

// Shutdown - waits for current sessions to complete before closing
func (srv *Server) Shutdown(ctx context.Context) error {
	atomic.StoreInt32(&srv.inShutdown, 1)
	srv.closeShutdownChan()

	// wait for up to 30 seconds to allow the current sessions to
	// end
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()

	for range 300 {
		// wait for open sessions to close
		if atomic.LoadInt32(&srv.openSessions) == 0 {
			break
		}

		select {
		case <-timer.C:
			timer.Reset(100 * time.Millisecond)
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}

	return nil
}

// Function called to handle connection requests.
func (s *session) serve() {
	defer atomic.AddInt32(&s.srv.openSessions, -1)
	// pass the connection into the defer function to ensure it is closed,
	// otherwise results in a 5s timeout for each connection
	defer func(c net.Conn) { _ = c.Close() }(s.conn)

	var gotEHLO bool
	var from string
	var gotFROM bool
	var to []string
	var acceptedRecipients int
	var hasRejectedRecipients bool
	var buffer bytes.Buffer
	resetTransaction := func() {
		from = ""
		gotFROM = false
		to = nil
		acceptedRecipients = 0
		hasRejectedRecipients = false
		buffer.Reset()
	}

	// RFC 5321 specifies support for minimum of 100 recipients is required.
	maxRecipients := s.srv.MaxRecipients
	if maxRecipients == 0 {
		maxRecipients = 100
	}

	// Send banner.
	s.writef("220 %s %s ESMTP Service ready", s.srv.Hostname, s.srv.AppName)

loop:
	for {
		// Attempt to read a line from the socket.
		// On timeout, send a timeout message and return from serve().
		// On error, assume the client has gone away i.e. return from serve().
		line, err := s.readLine()
		if err != nil {
			if errors.Is(err, errCommandLineTooLong) {
				s.writef("%s", err.Error())
				break
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
			}
			break
		}

		verb, args := s.parseLine(line)

		switch verb {
		case "HELO", "EHLO":
			if args == "" {
				s.writef("501 5.5.4 Syntax error (greeting argument required)")
				break
			}
			if unsafeGreetingArgument(args) {
				s.writef("501 5.5.4 Syntax error (invalid greeting argument)")
				break
			}
			s.remoteName = args
			if verb == "HELO" {
				s.writef("250 %s greets %s", s.srv.Hostname, s.remoteName)
			} else {
				s.writef("%s", s.makeEHLOResponse())
			}

			// A successful greeting has the same effect as RSET.
			gotEHLO = true
			resetTransaction()
		case "MAIL":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			if !gotEHLO {
				s.writef("503 5.5.1 Bad sequence of commands (HELO/EHLO required before MAIL)")
				break
			}
			if acceptedRecipients > 0 {
				s.writef("503 5.5.1 Bad sequence of commands (RSET/HELO/EHLO required before MAIL)")
				break
			}
			match, err := extractAndValidateAddress(mailFromRE, args)
			if match == nil {
				resetTransaction()
				if err != nil {
					s.writef("%s", err.Error())
				} else {
					s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid FROM parameter)")
				}
			} else {
				// MessagePit Chaos
				if fail, code := chaos.Config.Sender.Trigger(); fail {
					resetTransaction()
					s.writef("%d Chaos sender error", code)
					break
				}

				if err := validateMailParameters(match[3], s.srv.MaxSize); err != nil {
					// A failed MAIL declaration must not retain a previous sender.
					resetTransaction()
					s.writef("%s", err.Error())
					break
				}
				from = match[1]
				gotFROM = true
				s.writef("250 2.1.0 Ok")
			}

			to = nil
			acceptedRecipients = 0
			hasRejectedRecipients = false
			buffer.Reset()
		case "RCPT":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			if !gotFROM {
				s.writef("503 5.5.1 Bad sequence of commands (MAIL required before RCPT)")
				break
			}

			match, err := extractAndValidateAddress(rcptToRE, args)
			if match == nil {
				if err != nil {
					s.writef("%s", err.Error())
				} else {
					s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid TO parameter)")
				}
			} else {
				// MessagePit Chaos
				if fail, code := chaos.Config.Recipient.Trigger(); fail {
					s.writef("%d Chaos recipient error", code)
					break
				}

				if acceptedRecipients >= maxRecipients {
					s.writef("452 4.5.3 Too many recipients")
				} else {
					accept := true
					if s.srv.HandlerRcpt != nil {
						accept = s.srv.HandlerRcpt(s.conn.RemoteAddr(), from, match[1])
					}
					if accept {
						to = append(to, match[1])
						acceptedRecipients++
						s.writef("250 2.1.5 Ok")
					} else if s.srv.IgnoreRejectedRecipients {
						hasRejectedRecipients = true
						acceptedRecipients++
						s.writef("250 2.1.5 Ok")
					} else {
						s.writef("550 5.1.0 Requested action not taken: mailbox unavailable")
					}
				}
			}
		case "DATA":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			hasRecipients := len(to) > 0 || hasRejectedRecipients
			if !gotFROM || !hasRecipients {
				s.writef("503 5.5.1 Bad sequence of commands (MAIL & RCPT required before DATA)")
				break
			}
			if s.rejectArguments(args) {
				break
			}

			s.writef("354 Start mail input; end with <CR><LF>.<CR><LF>")

			// Attempt to read message body from the socket.
			// On timeout, send a timeout message and return from serve().
			// On net.Error, assume the client has gone away i.e. return from serve().
			// Only an oversized message has been drained through the DATA terminator.
			data, err := s.readData()
			if err != nil {
				if errors.Is(err, errDataDrainLimit) {
					// The terminator was not found within the drain budget. Reply
					// briefly, then close without treating DATA as commands.
					s.writefTimeout(dataDrainReplyTimeout, "%s", maxSizeExceeded(s.srv.MaxSize))
					break loop
				}
				switch err := err.(type) {
				case net.Error:
					if err.Timeout() {
						s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
					}
					break loop
				case maxSizeExceededError:
					resetTransaction()
					s.writef("%s", err.Error())
					continue
				default:
					s.writef("451 4.3.0 Requested action aborted: local error in processing")
					break loop
				}
			}

			// Create Received header & write message body into buffer.
			buffer.Reset()
			if len(to) > 0 {
				buffer.Write(s.makeHeaders(smtpTraceRecipients(to, data)))
			}
			buffer.Write(data)

			// Pass mail on to handler only if there are valid recipients.
			var handlerErr error
			var msgID string
			if len(to) > 0 && s.srv.Handler != nil {
				handlerErr = s.srv.Handler(s.conn.RemoteAddr(), from, to, buffer.Bytes())
			} else if len(to) > 0 && s.srv.MsgIDHandler != nil {
				msgID, handlerErr = s.srv.MsgIDHandler(s.conn.RemoteAddr(), from, to, buffer.Bytes(), s.username)
			} else {
				if hasRejectedRecipients && Debug {
					if s.srv.LogWrite != nil {
						s.srv.LogWrite(s.remoteIP, "DEBUG", "Message from sender silently dropped (rejected recipients)")
					} else {
						log.Printf("%s DEBUG Message from sender silently dropped (rejected recipients)", s.remoteIP)
					}
				}
			}

			// DATA is complete even when processing fails; keep only connection state.
			resetTransaction()
			if handlerErr != nil {
				reply := dataHandlerErrorReply(handlerErr)
				s.writef("%s", reply)
				if strings.HasPrefix(reply, "421 ") {
					break loop
				}
			} else if msgID != "" {
				s.writef("250 2.0.0 Ok: queued as %s", msgID)
			} else {
				s.writef("250 2.0.0 Ok: queued")
			}
		case "QUIT":
			if s.rejectArguments(args) {
				break
			}
			s.writef("221 2.0.0 %s %s ESMTP Service closing transmission channel", s.srv.Hostname, s.srv.AppName)
			break loop
		case "RSET":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.rejectArguments(args) {
				break
			}
			s.writef("250 2.0.0 Ok")
			resetTransaction()
		case "NOOP":
			s.writef("250 2.0.0 Ok")
		case "XCLIENT":
			if s.xClientTrust {
				fields, ok := parseXCLIENT(args)
				if !ok {
					s.writef("501 5.5.4 Invalid XCLIENT parameters")
					break
				}
				s.applyXCLIENT(args, fields)
			}
			s.writef("250 2.0.0 Ok")
		case "HELP", "VRFY", "EXPN":
			// See RFC 5321 section 4.2.4 for usage of 500 & 502 response codes.
			s.writef("502 5.5.1 Command not implemented")
		case "STARTTLS":
			// Parameters are not allowed (RFC 3207 section 4).
			if s.rejectArguments(args) {
				break
			}

			// Handle case where TLS is requested but not configured (and therefore not listed as a service extension).
			if s.srv.TLSConfig == nil {
				s.writef("502 5.5.1 Command not implemented")
				break
			}

			// Handle case where STARTTLS is received when TLS is already in use.
			if s.tls {
				s.writef("503 5.5.1 Bad sequence of commands (TLS already in use)")
				break
			}

			s.writef("220 2.0.0 Ready to start TLS")

			// Establish a TLS connection with the client.
			tlsConn := tls.Server(&smtpBufferedConn{Conn: s.conn, reader: s.br}, s.srv.TLSConfig)
			err := tlsConn.Handshake()
			if err != nil {
				// TLS bytes are already on the connection; a plaintext SMTP reply
				// would be ambiguous and the channel cannot safely be reused.
				break loop
			}

			// TLS handshake succeeded, switch to using the TLS connection.
			s.conn = tlsConn
			s.br = bufio.NewReader(s.conn)
			s.bw = bufio.NewWriter(s.conn)
			s.tls = true

			// RFC 3207 returns the protocol to its initial state after STARTTLS.
			gotEHLO = false
			s.remoteName = ""
			s.remoteIP, s.remoteHost = s.peerIP, s.peerHost
			s.xClient, s.xClientADDR, s.xClientNAME = "", "", ""
			s.authenticated = false
			s.authInProgress = false
			s.username = nil
			resetTransaction()
		case "AUTH":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			// Handle case where AUTH is requested but not configured (and therefore not listed as a service extension).
			if s.srv.AuthHandler == nil {
				s.writef("502 5.5.1 Command not implemented")
				break
			}

			// Handle case where AUTH is received when already authenticated.
			if s.authenticated {
				s.writef("503 5.5.1 Bad sequence of commands (already authenticated for this session)")
				break
			}

			// RFC 4954 specifies that AUTH is not permitted during mail transactions.
			if gotFROM || len(to) > 0 {
				s.writef("503 5.5.1 Bad sequence of commands (AUTH not permitted during mail transaction)")
				break
			}
			if s.lineHasExtraCR {
				s.writef("%s", errAuthInvalidEncoding)
				break
			}

			// RFC 4954 requires a mechanism parameter.
			authType, authArgs := s.parseLine(args)
			if authType == "" {
				s.writef("501 5.5.4 Malformed AUTH input (argument required)")
				break
			}

			// RFC 4954 requires rejecting unsupported authentication mechanisms with a 504 response.
			allowedAuth := s.authMechs()
			if allowed, found := allowedAuth[authType]; !found || !allowed {
				s.writef("504 5.5.4 Unrecognized authentication type")
				break
			}
			if authType == "CRAM-MD5" && authArgs != "" {
				s.writef("501 5.7.0 CRAM-MD5 does not accept an initial response")
				break
			}

			// MessagePit Chaos
			if fail, code := chaos.Config.Authentication.Trigger(); fail {
				s.writef("%d Chaos authentication error", code)
				break
			}

			// RFC 4954 also specifies that ESMTP code 5.5.4 ("Invalid command arguments") should be returned
			// when attempting to use an unsupported authentication type.
			// Many servers return 5.7.4 ("Security features not supported") instead.
			s.authInProgress = true
			switch authType {
			case "PLAIN":
				s.authenticated, err = s.handleAuthPlain(authArgs)
			case "LOGIN":
				s.authenticated, err = s.handleAuthLogin(authArgs)
			case "CRAM-MD5":
				s.authenticated, err = s.handleAuthCramMD5()
			}
			s.authInProgress = false

			if err != nil {
				// An error always fails authentication, even if a handler also returned true.
				s.authenticated = false
				s.username = nil
				if errors.Is(err, errCommandLineTooLong) {
					s.writef("%s", err.Error())
					break loop
				}
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
					break loop
				}

				reply := smtpErrorReply(err, "454 4.7.0 Authentication temporarily unavailable")
				s.writef("%s", reply)
				if strings.HasPrefix(reply, "421 ") {
					break loop
				}
				break
			}

			if s.authenticated {
				s.writef("235 2.7.0 Authentication successful")
			} else {
				s.writef("535 5.7.8 Authentication credentials invalid")
			}
		default:
			// See RFC 5321 section 4.2.4 for usage of 500 & 502 response codes.
			s.writef("500 5.5.2 Syntax error, command unrecognized")
		}
	}
}

func (s *session) rejectArguments(args string) bool {
	if args == "" {
		return false
	}
	s.writef("501 5.5.2 Syntax error (no parameters allowed)")
	return true
}

func unsafeGreetingArgument(args string) bool {
	return strings.IndexFunc(args, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) >= 0
}

func dataHandlerErrorReply(err error) string {
	return smtpErrorReply(err, "451 4.3.5 Unable to process mail")
}

// Handler errors may provide a single negative SMTP reply, but never a success
// code, a continuation line, or control characters that could forge a reply.
func smtpErrorReply(err error, fallback string) string {
	reply := err.Error()
	if len(reply) < 5 || len(reply) > 510 || (reply[0] != '4' && reply[0] != '5') ||
		reply[1] < '0' || reply[1] > '9' || reply[2] < '0' || reply[2] > '9' || reply[3] != ' ' ||
		!utf8.ValidString(reply) || strings.IndexFunc(reply, unicode.IsControl) >= 0 || strings.TrimSpace(reply[4:]) == "" {
		return fallback
	}
	return reply
}

// Wrapper function for writing a complete line to the socket.
func (s *session) writef(format string, args ...any) {
	s.writefTimeout(s.srv.Timeout, format, args...)
}

func (s *session) writefTimeout(timeout time.Duration, format string, args ...any) {
	if timeout > 0 {
		_ = s.conn.SetWriteDeadline(time.Now().Add(timeout))
	}

	line := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintf(s.bw, "%s\r\n", line)
	_ = s.bw.Flush()

	if Debug {
		verb := "WROTE"
		if s.srv.LogWrite != nil {
			s.srv.LogWrite(s.remoteIP, verb, line)
		} else {
			log.Println(s.remoteIP, verb, line)
		}
	}
}

// Read a complete line from the socket.
func (s *session) readLine() (string, error) {
	if s.srv.Timeout > 0 {
		_ = s.conn.SetReadDeadline(time.Now().Add(s.srv.Timeout))
	}

	var data []byte
	for {
		fragment, err := s.br.ReadSlice('\n')
		if len(data)+len(fragment) > maxCommandLineBytes {
			return "", errCommandLineTooLong
		}
		data = append(data, fragment...)
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
	}
	// Keep track of stray CR before the compatibility whitespace trim.
	raw := data[:len(data)-1] // ReadSlice consumed the terminating LF.
	if len(raw) > 0 && raw[len(raw)-1] == '\r' {
		raw = raw[:len(raw)-1]
	}
	s.lineHasExtraCR = bytes.IndexByte(raw, '\r') >= 0
	line := strings.TrimSpace(string(data)) // Strip trailing \r\n

	if Debug {
		verb := "READ"
		loggedLine := line
		// Redact authentication payloads even when an invalid separator makes
		// the command unrecognizable to the SMTP parser.
		if s.authInProgress || (len(line) >= 4 && strings.EqualFold(line[:4], "AUTH")) {
			loggedLine = "[authentication data redacted]"
		} else {
			verb, args := s.parseLine(line)
			switch verb {
			case "HELO", "EHLO":
				if unsafeGreetingArgument(args) {
					loggedLine = "[invalid greeting redacted]"
				}
			case "MAIL", "RCPT", "DATA", "QUIT", "RSET", "NOOP", "XCLIENT", "HELP", "VRFY", "EXPN", "STARTTLS":
			default:
				// Unknown commands can themselves be malformed credentials.
				loggedLine = "[unrecognized command redacted]"
			}
		}
		if s.srv.LogRead != nil {
			s.srv.LogRead(s.remoteIP, verb, loggedLine)
		} else {
			log.Println(s.remoteIP, verb, loggedLine)
		}
	}

	return line, nil
}

// Parse a line read from the socket.
func (s *session) parseLine(line string) (verb string, args string) {
	if before, after, ok := strings.Cut(line, " "); ok {
		verb = strings.ToUpper(before)
		args = strings.TrimSpace(after)
	} else {
		verb = strings.ToUpper(line)
		args = ""
	}
	return verb, args
}

// Read the message data following a DATA command.
func (s *session) readData() ([]byte, error) {
	return s.readDataWithDrainLimit(maxDataDrainBytes, maxDataDrainDuration)
}

// readDataWithDrainLimit keeps a small bounded opportunity to recover an
// oversized transaction. A longer or stalled drain requires closing the
// connection because its remaining input cannot safely be parsed as commands.
func (s *session) readDataWithDrainLimit(drainBytes int, drainDuration time.Duration) ([]byte, error) {
	var data []byte
	lineStart := true
	tooLarge := false
	drained := 0
	var drainDeadline time.Time
	for {
		now := time.Now()
		if tooLarge && !now.Before(drainDeadline) {
			return nil, errDataDrainLimit
		}
		var deadline time.Time
		if s.srv.Timeout > 0 {
			deadline = now.Add(s.srv.Timeout)
		}
		if tooLarge && (deadline.IsZero() || drainDeadline.Before(deadline)) {
			deadline = drainDeadline
		}
		if s.conn != nil && !deadline.IsZero() {
			_ = s.conn.SetReadDeadline(deadline)
		}

		line, err := s.br.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull {
			if tooLarge && !time.Now().Before(drainDeadline) {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					return nil, errDataDrainLimit
				}
			}
			return nil, err
		}
		// Handle end of data denoted by lone period (\r\n.\r\n)
		if lineStart && err == nil && bytes.Equal(line, []byte(".\r\n")) {
			if tooLarge {
				if s.srv.Timeout == 0 && s.conn != nil {
					_ = s.conn.SetReadDeadline(time.Time{})
				}
				return nil, maxSizeExceeded(s.srv.MaxSize)
			}
			break
		}
		wireBytes := len(line)
		// Remove leading period (RFC 5321 section 4.5.2)
		if lineStart && len(line) > 0 && line[0] == '.' {
			line = line[1:]
		}

		// A completed, reasonably sized drain preserves same-session recovery.
		if !tooLarge && s.srv.MaxSize > 0 && len(data)+len(line) > s.srv.MaxSize {
			tooLarge = true
			drainDeadline = time.Now().Add(drainDuration)
			drained = wireBytes - (s.srv.MaxSize - len(data))
		} else if tooLarge {
			drained += wireBytes
		}
		if tooLarge && drained > drainBytes {
			return nil, errDataDrainLimit
		}
		if !tooLarge {
			data = append(data, line...)
		}
		lineStart = err == nil
	}
	return data, nil
}

// Create a trace header without disclosing one recipient to other recipients.
func (s *session) makeHeaders(to []string) []byte {
	var buffer bytes.Buffer
	now := time.Now().Format("Mon, 2 Jan 2006 15:04:05 -0700 (MST)")
	buffer.WriteString(fmt.Sprintf("Received: from %s (%s [%s])\r\n", s.remoteName, s.remoteHost, s.remoteIP))
	buffer.WriteString(fmt.Sprintf("        by %s (%s) with SMTP", s.srv.Hostname, s.srv.AppName))
	if len(to) == 1 {
		buffer.WriteString(fmt.Sprintf("\r\n        for <%s>", to[0]))
	}
	buffer.WriteString(fmt.Sprintf("; %s\r\n", now))
	return buffer.Bytes()
}

// The envelope can be replaced by an expansion header after this trace is
// created. Keep the server-generated trace free of that private routing data.
func smtpTraceRecipients(to []string, data []byte) []string {
	if len(to) != 1 {
		return to
	}
	message, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if len(textproto.MIMEHeader(message.Header).Values("X-Mailgun-Recipient-Variables")) != 0 {
		return nil
	}
	if kind, _, err := mime.ParseMediaType(message.Header.Get("Content-Type")); err == nil && kind == "multipart/mailgun-variables" {
		return nil
	}
	fields, err := smtpAPIFields(message.Header)
	if err != nil {
		return nil
	}
	for _, name := range []string{"to", "sub", "send_each_at"} {
		if _, exists := fields[name]; exists {
			return nil
		}
	}
	return to
}

// Determine allowed authentication mechanisms.
// RFC 4954 specifies that plaintext authentication mechanisms such as LOGIN and PLAIN require a TLS connection.
// This can be explicitly overridden e.g. setting s.srv.AuthMechs["LOGIN"] = true.
func (s *session) authMechs() (mechs map[string]bool) {
	mechs = map[string]bool{"LOGIN": s.tls, "PLAIN": s.tls, "CRAM-MD5": true}

	for mech := range mechs {
		allowed, found := s.srv.AuthMechs[mech]
		if found {
			mechs[mech] = allowed
		}
	}

	return
}

// Create the greeting string sent in response to an EHLO command.
func (s *session) makeEHLOResponse() (response string) {
	response = fmt.Sprintf("250-%s greets %s\r\n", s.srv.Hostname, s.remoteName)

	// RFC 1870 specifies that "SIZE 0" indicates no maximum size is in force.
	response += fmt.Sprintf("250-SIZE %d\r\n", s.srv.MaxSize)
	response += "250-PIPELINING\r\n"

	// Only list STARTTLS if TLS is configured, but not currently in use.
	if s.srv.TLSConfig != nil && !s.tls {
		response += "250-STARTTLS\r\n"
	}

	// Only list AUTH if an AuthHandler is configured and at least one mechanism is allowed.
	if s.srv.AuthHandler != nil {
		var mechs []string
		for mech, allowed := range s.authMechs() {
			if allowed {
				mechs = append(mechs, mech)
			}
		}
		if len(mechs) > 0 {
			response += "250-AUTH " + strings.Join(mechs, " ") + "\r\n"
		}
	}

	response += "250-ENHANCEDSTATUSCODES\r\n"
	// RFC 6531 specifies that the presence of SMTPUTF8 should include 8BITMIME
	// "Servers offering this extension MUST provide support for, and announce, the 8BITMIME extension"
	// https://www.rfc-editor.org/rfc/rfc6531#section-3.1:
	response += "250-8BITMIME\r\n"
	response += "250 SMTPUTF8" // last entry must use a space instead of a dash
	return
}

func (s *session) setAuthenticatedIdentity(username []byte) {
	name := ""
	if s.srv.AuthIdentity != nil {
		name = s.srv.AuthIdentity(username)
	} else {
		name = string(username)
	}
	s.username = &name
}

// Go's base64 decoder ignores CR and LF, which are not part of an SMTP SASL response.
func (s *session) decodeSMTPAuthResponse(value string) ([]byte, error) {
	if !s.lineHasExtraCR && !strings.ContainsAny(value, "\r\n") {
		if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
			return decoded, nil
		}
	}
	return nil, errAuthInvalidEncoding
}

func (s *session) handleAuthLogin(arg string) (bool, error) {
	var err error

	if arg == "" {
		s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte("Username:")))
		arg, err = s.readLine()
		if err != nil {
			return false, err
		}
	}

	username, err := s.decodeSMTPAuthResponse(arg)
	if err != nil {
		return false, err
	}

	s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
	line, err := s.readLine()
	if err != nil {
		return false, err
	}

	password, err := s.decodeSMTPAuthResponse(line)
	if err != nil {
		return false, err
	}

	// Validate credentials.
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "LOGIN", username, password, nil)
	if authenticated && err == nil {
		s.setAuthenticatedIdentity(username)
	} else {
		s.username = nil
	}

	return authenticated, err
}

func (s *session) handleAuthPlain(arg string) (bool, error) {
	var err error

	// If fast mode (AUTH PLAIN [arg]) is not used, prompt for credentials.
	if arg == "" {
		s.writef("334 ")
		arg, err = s.readLine()
		if err != nil {
			return false, err
		}
	}

	data, err := s.decodeSMTPAuthResponse(arg)
	if err != nil {
		return false, err
	}

	parts := bytes.Split(data, []byte{0})
	if len(parts) != 3 {
		return false, errors.New("501 5.5.2 Syntax error (unable to parse)")
	}
	// This callback authenticates one identity and does not support delegation.
	if len(parts[0]) != 0 && !bytes.Equal(parts[0], parts[1]) {
		s.username = nil
		return false, nil
	}

	// Validate credentials.
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "PLAIN", parts[1], parts[2], nil)
	if authenticated && err == nil {
		s.setAuthenticatedIdentity(parts[1])
	} else {
		s.username = nil
	}

	return authenticated, err
}

func (s *session) handleAuthCramMD5() (bool, error) {
	shared := "<" + strconv.Itoa(os.Getpid()) + "." + strconv.Itoa(time.Now().Nanosecond()) + "@" + s.srv.Hostname + ">"

	s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte(shared)))

	data, err := s.readLine()
	if err != nil {
		return false, err
	}

	if data == "*" {
		return false, errors.New("501 5.7.0 Authentication cancelled")
	}

	buf, err := s.decodeSMTPAuthResponse(data)
	if err != nil {
		return false, err
	}

	fields := strings.Split(string(buf), " ")
	if len(fields) < 2 {
		return false, errors.New("501 5.5.2 Syntax error (unable to parse)")
	}

	// Validate credentials.
	username := []byte(fields[0])
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "CRAM-MD5", username, []byte(fields[1]), []byte(shared))
	if authenticated && err == nil {
		s.setAuthenticatedIdentity(username)
	} else {
		s.username = nil
	}

	return authenticated, err
}

// Extract and validate email address from a regex match.
// This ensures that only RFC 5322 compliant email addresses are accepted (if set).
func extractAndValidateAddress(re *regexp.Regexp, args string) ([]string, error) {
	match := re.FindStringSubmatch(args)
	if match == nil {
		return nil, nil
	}

	if strings.Contains(match[1], " ") {
		// Spaces are valid inside a quoted local part, but not elsewhere in a
		// mailbox path. ParseAddress below validates the quoting itself.
		at := strings.LastIndexByte(match[1], '@')
		if at < 2 || match[1][0] != '"' || match[1][at-1] != '"' ||
			strings.ContainsAny(match[1], "\t\r\n\v\f") || strings.ContainsAny(match[1][at:], " ()") {
			return nil, errors.New("553 5.1.3 The address is not a valid RFC 5321 address")
		}
	}

	// first argument will be the email address, validate it if not empty
	if match[1] != "" {
		a, err := mail.ParseAddress(match[1])
		if err != nil {
			return nil, errors.New("553 5.1.3 The address is not a valid RFC 5321 address")
		}

		// https://datatracker.ietf.org/doc/html/rfc5321#section-4.5.3.1
		// RFC states that the local part of an email address SHOULD not exceed 64 characters
		// and the domain part SHOULD not exceed 255 characters, however as per https://github.com/coreydaley/messagepit/issues/620
		// it appears that investigated mail servers do not actually implement this limit, but rather enforce
		// a much larger limit (ie: 1024 characters).
		if len(a.Address) > 1024 {
			return nil, errors.New("500 The address is too long")
		}
	}

	return match, nil
}
