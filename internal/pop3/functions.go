package pop3

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

const (
	maxPOP3CommandBytes = 255
	maxPOP3DrainBytes   = 64 << 10
)

var (
	errPOP3CommandTooLong    = errors.New("POP3 command line too long")
	errPOP3CommandDrainLimit = errors.New("POP3 command drain limit exceeded")
)

// readPOP3CommandLine discards an oversized line without buffering it in full.
func readPOP3CommandLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadSlice('\n')
	total := len(line)
	for err == bufio.ErrBufferFull {
		if total >= maxPOP3DrainBytes {
			return "", errPOP3CommandDrainLimit
		}
		line, err = reader.ReadSlice('\n')
		total += len(line)
	}
	if err != nil {
		return "", err
	}
	if total > maxPOP3DrainBytes {
		return "", errPOP3CommandDrainLimit
	}
	if total > maxPOP3CommandBytes {
		return "", errPOP3CommandTooLong
	}
	return string(line), nil
}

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

// sendMultilineReader emits one message without buffering the entire capture.
func sendMultilineReader(dst io.Writer, src io.Reader) error {
	w := bufio.NewWriterSize(dst, 32<<10)
	buf := make([]byte, 32<<10)
	atLineStart, hasData := true, false
	var last byte
	for {
		n, readErr := src.Read(buf)
		for _, b := range buf[:n] {
			if atLineStart && b == '.' {
				if err := w.WriteByte('.'); err != nil {
					return err
				}
			}
			if b == '\n' && last != '\r' {
				if err := w.WriteByte('\r'); err != nil {
					return err
				}
			}
			if err := w.WriteByte(b); err != nil {
				return err
			}
			last, hasData, atLineStart = b, true, b == '\n'
		}
		if readErr != nil {
			if readErr != io.EOF {
				return readErr
			}
			break
		}
	}
	if hasData && last != '\n' {
		if _, err := w.WriteString("\r\n"); err != nil {
			return err
		}
	}
	return w.Flush()
}

// Get the latest 100 messages
func getMessages() ([]message, error) {
	messages := []message{}
	list, err := storage.List(0, 0, 100)
	if err != nil {
		return messages, err
	}

	for _, m := range list {
		size, err := getMessageWireSize(m.ID)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message{ID: m.ID, Size: size})
	}

	return messages, nil
}

func getMessageWireSize(id string) (uint64, error) {
	r, err := storage.OpenStandaloneEmailReader(context.Background(), id)
	if err != nil {
		return 0, err
	}
	var size wireSizeCounter
	_, err = io.Copy(&size, r)
	if closeErr := r.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	return size.total(), nil
}

// wireSizeCounter counts CRLF-normalized message bytes before dot stuffing.
type wireSizeCounter struct {
	size    uint64
	last    byte
	hasData bool
}

func (c *wireSizeCounter) Write(p []byte) (int, error) {
	for _, b := range p {
		c.size++
		if b == '\n' && c.last != '\r' {
			c.size++
		}
		c.last = b
		c.hasData = true
	}
	return len(p), nil
}

func (c *wireSizeCounter) total() uint64 {
	if c.hasData && c.last != '\n' {
		return c.size + 2
	}
	return c.size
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
