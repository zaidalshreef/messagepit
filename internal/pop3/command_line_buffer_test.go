package pop3

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

func TestPOP3CommandReaderSmallBufferAndDrainBound(t *testing.T) {
	valid := "USER " + strings.Repeat("a", 248) + "\r\n"
	oversized := "PASS " + strings.Repeat("b", 249) + "\r\n"
	for _, size := range []int{16, 32, 64} {
		reader := bufio.NewReaderSize(strings.NewReader(valid+oversized+"NOOP\r\n"), size)
		if got, err := readPOP3CommandLine(reader); err != nil || got != valid {
			t.Errorf("reader size %d lost a valid fragmented command", size)
		}
		if _, err := readPOP3CommandLine(reader); !errors.Is(err, errPOP3CommandTooLong) {
			t.Errorf("reader size %d accepted an oversized command", size)
		}
		if got, err := readPOP3CommandLine(reader); err != nil || got != "NOOP\r\n" {
			t.Errorf("reader size %d lost a subsequent command", size)
		}
	}
	// A caller with a large buffer still must not consume beyond the drain cap.
	reader := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", maxPOP3DrainBytes+17)+"\nNOOP\r\n"), maxPOP3DrainBytes+64)
	if _, err := readPOP3CommandLine(reader); !errors.Is(err, errPOP3CommandDrainLimit) {
		t.Fatal("unterminated oversized command did not hit the drain bound")
	}
	if next, err := reader.ReadByte(); err != nil || next != 'x' {
		t.Fatal("reader consumed input beyond the drain bound")
	}
}
