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
	maxPOP3Messages     = 1000
	maxPOP3ScanBytes    = 128 << 20
)

var (
	errPOP3CommandTooLong    = errors.New("POP3 command line too long")
	errPOP3CommandDrainLimit = errors.New("POP3 command drain limit exceeded")
	errPOP3MessageLimit      = errors.New("POP3 maildrop exceeds message limit")
	errPOP3ScanLimit         = errors.New("POP3 maildrop exceeds login scan limit")
)

// readPOP3CommandLine discards an oversized line without buffering it in full.
func readPOP3CommandLine(reader *bufio.Reader) (string, error) {
	var command [maxPOP3CommandBytes]byte
	for n := 0; n < maxPOP3DrainBytes; n++ {
		b, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		if n < len(command) {
			command[n] = b
		}
		if b == '\n' {
			if n >= len(command) {
				return "", errPOP3CommandTooLong
			}
			return string(command[:n+1]), nil
		}
	}
	return "", errPOP3CommandDrainLimit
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

// getMessages opens the entire bounded maildrop or fails without a partial view.
func getMessages() ([]message, error) {
	list, err := storage.List(0, 0, maxPOP3Messages+1)
	if err != nil {
		return nil, err
	}
	if len(list) > maxPOP3Messages {
		return nil, errPOP3MessageLimit
	}
	remaining := uint64(maxPOP3ScanBytes)
	for _, m := range list {
		if m.Size > remaining {
			return nil, errPOP3ScanLimit
		}
		remaining -= m.Size
	}

	messages := make([]message, 0, len(list))
	budget := &pop3ScanBudget{stored: maxPOP3ScanBytes, decoded: maxPOP3ScanBytes}
	for _, m := range list {
		size, err := getMessageWireSize(m.ID, budget)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message{ID: m.ID, Size: size})
	}

	return messages, nil
}

type pop3ScanBudget struct {
	stored  int64
	decoded int64
}

func getMessageWireSize(id string, budget *pop3ScanBudget) (uint64, error) {
	r, stored, err := storage.OpenStandaloneEmailReader(context.Background(), id)
	if err != nil {
		return 0, err
	}
	if budget != nil && stored > budget.stored {
		_ = r.Close()
		return 0, errPOP3ScanLimit
	}
	var source io.Reader = r
	if budget != nil {
		budget.stored -= stored
		// Read one extra byte to detect a capture whose metadata understates it.
		source = io.LimitReader(r, budget.decoded+1)
	}
	var size wireSizeCounter
	n, err := io.Copy(&size, source)
	if closeErr := r.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	if budget != nil {
		if n > budget.decoded {
			return 0, errPOP3ScanLimit
		}
		budget.decoded -= n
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
