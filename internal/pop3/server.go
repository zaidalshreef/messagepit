// Package pop3 is a simple POP3 server for MessagePit.
// By default it is disabled unless password credentials have been loaded.
//
// References: https://github.com/r0stig/golang-pop3 | https://github.com/inbucket/inbucket
// See RFC: https://datatracker.ietf.org/doc/html/rfc1939
package pop3

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

const (
	// AUTHORIZATION is the initial state
	AUTHORIZATION = 1
	// TRANSACTION is the state after login
	TRANSACTION = 2
	// UPDATE is the state before closing
	UPDATE = 3
)

// Run will start the POP3 server if enabled
func Run() {
	if auth.POP3Credentials == nil || config.POP3Listen == "" {
		// POP3 server is disabled without authentication
		return
	}

	var listener net.Listener
	var err error

	if config.POP3TLSCert != "" {
		cer, err2 := tls.LoadX509KeyPair(config.POP3TLSCert, config.POP3TLSKey)
		if err2 != nil {
			logger.Log().Errorf("[pop3] %s", err2.Error())
			return
		}

		tlsConfig := &tls.Config{
			Certificates: []tls.Certificate{cer},
			MinVersion:   tls.VersionTLS12,
		}

		listener, err = tls.Listen("tcp", config.POP3Listen, tlsConfig)
	} else {
		// unencrypted
		listener, err = net.Listen("tcp", config.POP3Listen)
	}

	if err != nil {
		logger.Log().Errorf("[pop3] %s", err.Error())
		return
	}

	logger.Log().Infof("[pop3] starting on %s", config.POP3Listen)

	for {
		conn, err := listener.Accept()
		if err != nil {
			logger.Log().Errorf("[pop3] accept error: %s", err.Error())
			continue
		}

		// run as goroutine
		go handleClient(conn)
	}
}

type message struct {
	ID   string
	Size uint64
}

func handleClient(conn net.Conn) {
	var (
		user     = ""
		state    = AUTHORIZATION // Start with AUTHORIZATION state
		toDelete []string        // Track messages marked for deletion
		messages []message
	)

	defer func() {
		if err := conn.Close(); err != nil {
			logger.Log().Errorf("[pop3] %s", err.Error())
		}
	}()

	reader := bufio.NewReader(conn)

	logger.Log().Debugf("[pop3] connection opened by %s", conn.RemoteAddr().String())

	// First welcome the new connection
	serverName := "MessagePit"
	if config.Label != "" {
		serverName = fmt.Sprintf("MessagePit (%s)", config.Label)
	}
	sendResponse(conn, fmt.Sprintf("+OK %s POP3 server", serverName))

	// Set 10 minutes timeout according to RFC1939
	timeoutDuration := 600 * time.Second

	for {
		// Set read deadline
		if err := conn.SetReadDeadline(time.Now().Add(timeoutDuration)); err != nil {
			logger.Log().Errorf("[pop3] %s", err.Error())
			return
		}

		// Reads a line from the client
		rawLine, err := readPOP3CommandLine(reader)
		if err == errPOP3CommandTooLong {
			sendResponse(conn, "-ERR command line too long")
			continue
		}
		if err != nil {
			if err == io.EOF {
				logger.Log().Debugf("[pop3] client disconnected: %s", conn.RemoteAddr().String())
			} else {
				logger.Log().Errorf("[pop3] read error: %s", err.Error())
			}
			return
		}

		// Parses the command
		cmd, args := getCommand(rawLine)
		cmd = strings.ToUpper(cmd) // Commands in the POP3 are case-insensitive

		// Never log command arguments: PASS and unsupported authentication
		// commands can carry credentials, including on malformed requests.
		logger.Log().Debugf("[pop3] received: %s (%s)", safeCommandName(cmd), conn.RemoteAddr().String())

		switch cmd {
		case "CAPA":
			if len(args) != 0 {
				sendResponse(conn, "-ERR CAPA takes no arguments")
				continue
			}
			// List our capabilities per RFC2449
			sendResponse(conn, "+OK capability list follows")
			sendResponse(conn, "TOP")
			sendResponse(conn, "USER")
			sendResponse(conn, "UIDL")
			sendResponse(conn, "IMPLEMENTATION MessagePit")
			sendResponse(conn, ".")
		case "USER":
			if state == AUTHORIZATION {
				if len(args) != 1 {
					sendResponse(conn, "-ERR must supply a user")
					return
				}
				sendResponse(conn, "+OK")
				user = args[0]
			} else {
				sendResponse(conn, "-ERR user already specified")
			}
		case "PASS":
			if state == AUTHORIZATION {
				if user == "" {
					sendResponse(conn, "-ERR must supply a user")
					return
				}
				if len(args) != 1 {
					sendResponse(conn, "-ERR must supply a password")
					return
				}

				pass := args[0]
				if authUser(user, pass) {
					var err error
					messages, err = getMessages()
					if err != nil {
						logger.Log().Errorf("[pop3] %s", err.Error())
						switch err {
						case errPOP3MessageLimit:
							sendResponse(conn, fmt.Sprintf("-ERR maildrop exceeds %d messages", maxPOP3Messages))
						case errPOP3ScanLimit:
							sendResponse(conn, "-ERR maildrop exceeds login scan limit")
						default:
							sendResponse(conn, "-ERR unable to open maildrop")
						}
						continue
					}
					state = TRANSACTION
					sendResponse(conn, "+OK signed in")
				} else {
					sendResponse(conn, "-ERR invalid password")
					logger.Log().Warnf("[pop3] failed login from %s", conn.RemoteAddr().String())
				}
			} else {
				sendResponse(conn, "-ERR user not specified")
			}
		case "STAT", "LIST", "UIDL", "RETR", "TOP", "NOOP", "DELE", "RSET":
			if state == TRANSACTION {
				handleTransactionCommand(conn, cmd, args, messages, &toDelete)
			} else {
				sendResponse(conn, "-ERR user not authenticated")
			}
		case "QUIT":
			if len(args) != 0 {
				sendResponse(conn, "-ERR QUIT takes no arguments")
				continue
			}
			// QUIT from a transaction enters UPDATE before acknowledging the client.
			if state == TRANSACTION && len(toDelete) > 0 {
				if err := storage.DeleteMessages(toDelete); err != nil {
					logger.Log().Errorf("[pop3] error deleting: %s", err.Error())
					sendResponse(conn, "-ERR unable to remove marked messages")
					return
				}
				// Update web UI to remove deleted messages.
				if storage.BroadcastFunc != nil {
					storage.BroadcastFunc("prune", nil)
				}
			}
			sendResponse(conn, "+OK goodbye")
			return
		default:
			sendResponse(conn, "-ERR unknown command")
		}
	}
}

func handleTransactionCommand(conn net.Conn, cmd string, args []string, messages []message, toDelete *[]string) {
	switch cmd {
	case "STAT", "NOOP", "RSET":
		if len(args) != 0 {
			sendResponse(conn, "-ERR command takes no arguments")
			return
		}
	case "LIST":
		if len(args) > 1 {
			sendResponse(conn, "-ERR LIST takes at most one argument")
			return
		}
	case "DELE":
		if len(args) != 1 {
			sendResponse(conn, "-ERR DELE requires one argument")
			return
		}
	}
	switch cmd {
	case "STAT":
		count, totalSize := visibleMessageTotals(messages, *toDelete)
		sendResponse(conn, fmt.Sprintf("+OK %d %d", count, totalSize))
	case "LIST":
		if len(args) > 0 {
			arg, _ := getSafeArg(args, 0)
			nr, err := strconv.Atoi(arg)
			if err != nil || nr < 1 || nr > len(messages) || slices.Contains(*toDelete, messages[nr-1].ID) {
				sendResponse(conn, "-ERR no such message")
				return
			}
			sendResponse(conn, fmt.Sprintf("+OK %d %d", nr, messages[nr-1].Size))
		} else {
			count, totalSize := visibleMessageTotals(messages, *toDelete)
			sendResponse(conn, fmt.Sprintf("+OK %d messages (%d octets)", count, totalSize))

			for row, m := range messages {
				if slices.Contains(*toDelete, m.ID) {
					continue
				}
				sendResponse(conn, fmt.Sprintf("%d %d", row+1, m.Size))
			}
			sendResponse(conn, ".")
		}
	case "UIDL":
		if len(args) > 1 {
			sendResponse(conn, "-ERR UIDL takes at most one argument")
		} else if len(args) == 1 {
			nr, err := strconv.Atoi(args[0])
			if err != nil {
				sendResponse(conn, "-ERR no such message")
				return
			}

			if nr < 1 || nr > len(messages) || slices.Contains(*toDelete, messages[nr-1].ID) {
				sendResponse(conn, "-ERR no such message")
				return
			}

			m := messages[nr-1]

			sendResponse(conn, fmt.Sprintf("+OK %d %s", nr, m.ID))
		} else {
			sendResponse(conn, "+OK unique-id listing follows")
			for row, m := range messages {
				if slices.Contains(*toDelete, m.ID) {
					continue
				}
				sendResponse(conn, fmt.Sprintf("%d %s", row+1, m.ID))
			}
			sendResponse(conn, ".")
		}

	case "RETR":
		if len(args) != 1 {
			sendResponse(conn, "-ERR no such message")
			return
		}

		nr, err := strconv.Atoi(args[0])
		if err != nil || nr < 1 || nr > len(messages) || slices.Contains(*toDelete, messages[nr-1].ID) {
			sendResponse(conn, "-ERR no such message")
			return
		}

		m := messages[nr-1]
		size, err := getMessageWireSize(m.ID, nil)
		if err != nil {
			sendResponse(conn, "-ERR no such message")
			return
		}
		r, _, err := storage.OpenStandaloneEmailReader(context.Background(), m.ID)
		if err != nil {
			sendResponse(conn, "-ERR no such message")
			return
		}
		sendResponse(conn, fmt.Sprintf("+OK %d octets", size))

		// When all lines of the response have been sent, a
		// final line is sent, consisting of a termination octet (decimal code
		// 046, ".") and a CRLF pair. If any line of the multi-line response
		// begins with the termination octet, the line is "byte-stuffed" by
		// pre-pending the termination octet to that line of the response.
		// @see: https://www.ietf.org/rfc/rfc1939.txt
		err = sendMultilineReader(conn, r)
		if closeErr := r.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			logger.Log().Errorf("[pop3] error reading message: %s", err.Error())
			_ = conn.Close()
			return
		}
		sendResponse(conn, ".")
	case "TOP":
		if len(args) != 2 {
			sendResponse(conn, "-ERR TOP requires two arguments")
			return
		}
		nr, err := strconv.Atoi(args[0])
		if err != nil || nr < 1 || nr > len(messages) {
			sendResponse(conn, "-ERR no such message")
			return
		}
		lines, err := strconv.Atoi(args[1])
		if err != nil || lines < 0 {
			sendResponse(conn, "-ERR TOP requires two arguments")
			return
		}

		m := messages[nr-1]
		if slices.Contains(*toDelete, m.ID) {
			sendResponse(conn, "-ERR no such message")
			return
		}
		headers, body, err := getTop(m.ID, lines)
		if err != nil {
			sendResponse(conn, err.Error())
			return
		}

		sendResponse(conn, "+OK top of message follows")
		data := headers + "\r\n\r\n" + body
		if err := sendMultilineReader(conn, strings.NewReader(data)); err != nil {
			logger.Log().Errorf("[pop3] error writing message: %s", err.Error())
			_ = conn.Close()
			return
		}
		sendResponse(conn, ".")
	case "NOOP":
		sendResponse(conn, "+OK")
	case "DELE":
		arg, _ := getSafeArg(args, 0)
		nr, err := strconv.Atoi(arg)
		if err != nil || nr < 1 || nr > len(messages) || slices.Contains(*toDelete, messages[nr-1].ID) {
			sendResponse(conn, "-ERR no such message")
			return
		}

		m := messages[nr-1]
		*toDelete = append(*toDelete, m.ID)
		sendResponse(conn, "+OK message marked for deletion")
	case "RSET":
		*toDelete = []string{}
		sendResponse(conn, "+OK")
	default:
		sendResponse(conn, "-ERR unknown command")
	}
}

func visibleMessageTotals(messages []message, marked []string) (int, uint64) {
	var count int
	var size uint64
	for _, m := range messages {
		if !slices.Contains(marked, m.ID) {
			count++
			size += m.Size
		}
	}
	return count, size
}
