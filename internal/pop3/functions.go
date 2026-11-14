package pop3

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func authUser(username, password string) bool {
	return auth.POP3Credentials.Match(username, password)
}

// Send a response with debug logging
func sendResponse(c net.Conn, m string) {
	_, _ = fmt.Fprintf(c, "%s\r\n", m)
	logger.Log().Debugf("[pop3] response: %s", m)

	if strings.HasPrefix(m, "-ERR ") {
		sub, _ := strings.CutPrefix(m, "-ERR ")
		storage.BroadcastClientError("error", "pop3", c.RemoteAddr().String(), sub)
	}
}

// Send a response without debug logging (for data)
func sendData(c net.Conn, m string) {
	_, _ = fmt.Fprintf(c, "%s\r\n", m)
}

// Write POP3 multiline content with one terminator-ready line ending.
func sendMultilineData(c net.Conn, data string) {
	if data == "" {
		return
	}
	if strings.HasPrefix(data, ".") {
		data = "." + data
	}
	data = strings.ReplaceAll(data, "\n.", "\n..")
	if strings.HasSuffix(data, "\r\n") {
		data = strings.TrimSuffix(data, "\r\n")
	} else if strings.HasSuffix(data, "\n") {
		data = strings.TrimSuffix(data, "\n")
	}
	sendData(c, data)
}

// Get the latest 100 messages
func getMessages() ([]message, error) {
	messages := []message{}
	list, err := storage.List(0, 0, 100)
	if err != nil {
		return messages, err
	}

	for _, m := range list {
		msg := message{}
		msg.ID = m.ID
		msg.Size = m.Size
		messages = append(messages, msg)
	}

	return messages, nil
}

// POP3 TOP command returns the headers, followed by the next x lines
func getTop(id string, nr int) (string, string, error) {
	raw, err := storage.GetMessageRaw(id)
	if err != nil {
		return "", "", errors.New("-ERR no such message")
	}

	// Captures may use either CRLF or LF; POP3 responses use CRLF.
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	header, remaining, hasBody := strings.Cut(normalized, "\n\n")
	var body strings.Builder
	for hasBody && nr > 0 && remaining != "" {
		line, rest, hasNewline := strings.Cut(remaining, "\n")
		body.WriteString(line)
		body.WriteString("\r\n")
		nr--
		if !hasNewline {
			break
		}
		remaining = rest
	}
	return strings.ReplaceAll(header, "\n", "\r\n"), body.String(), nil
}

// safeCommandName returns only known command names, never client-supplied
// arguments or malformed command text that could contain a credential.
func safeCommandName(cmd string) string {
	switch cmd {
	case "CAPA", "USER", "PASS", "AUTH", "APOP", "STLS", "STAT", "LIST", "UIDL", "RETR", "TOP", "NOOP", "DELE", "RSET", "QUIT":
		return cmd
	default:
		return "<unknown>"
	}
}

// cuts the line into command and arguments
func getCommand(line string) (string, []string) {
	line = strings.Trim(line, "\r \n")
	cmd := strings.Split(line, " ")
	return cmd[0], cmd[1:]
}

func getSafeArg(args []string, nr int) (string, error) {
	if nr < len(args) {
		return args[nr], nil
	}

	return "", errors.New("-ERR out of range")
}
