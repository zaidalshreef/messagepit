package server

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type assertionJUnit struct {
	XMLName xml.Name `xml:"testsuites"`
	Suites  []struct {
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Errors   int `xml:"errors,attr"`
		Cases    []struct {
			Name    string    `xml:"name,attr"`
			Failure *struct{} `xml:"failure"`
			Error   *struct{} `xml:"error"`
		} `xml:"testcase"`
	} `xml:"testsuite"`
}

func TestCaptureAssertionJUnitReport(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	const sensitiveBody = "synthetic-private-body-123456"
	const sensitiveSubject = "synthetic-private-subject"
	const sensitiveAddress = "private-recipient@example.test"
	const correlation = "private-correlation"
	const environment = "private-environment"
	secret := "mpt_synthetic." + strings.Repeat("A", 43)

	for _, tc := range []struct {
		name, want, label, wantDetail string
		env                           []string
		badServer                     bool
		cleanupFails                  bool
	}{
		{name: "matching capture", want: "pass", label: "signup-flow", env: []string{"MESSAGEPIT_JUNIT_NAME=signup-flow", "MESSAGEPIT_EXPECT_EMAIL_BODY=" + sensitiveBody}},
		{name: "absence check", want: "pass", env: []string{"MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_SMS=1"}},
		{name: "missing expected capture", want: "failure", wantDetail: "Expected captures were not found before the timeout.", env: []string{"MESSAGEPIT_EXPECT_EMAIL_BODY=private-not-present-654321"}},
		{name: "forbidden capture", want: "failure", wantDetail: "Unexpected captures were detected in a forbidden channel.", env: []string{"MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_EMAILS=1"}},
		{name: "unavailable server", want: "error", badServer: true},
		{name: "invalid input", want: "error", env: []string{"MESSAGEPIT_EXPECT_EMAILS=not-a-number"}},
		{name: "missing credential", want: "error", env: []string{"MESSAGEPIT_TOKEN="}},
		{name: "missing URL", want: "error", env: []string{"MESSAGEPIT_URL="}},
		{name: "missing environment", want: "error", env: []string{"MESSAGEPIT_ENVIRONMENT_ID="}},
		{name: "missing correlation", want: "error", env: []string{"MESSAGEPIT_CORRELATION_ID="}},
		{name: "invalid report name", want: "error", env: []string{`MESSAGEPIT_JUNIT_NAME=bad"<name>`}},
		{name: "non ASCII report name", want: "error", env: []string{"MESSAGEPIT_JUNIT_NAME=réservé"}},
		{name: "observation cleanup failure", want: "error", wantDetail: "The observation could not be cleaned up.", cleanupFails: true, env: []string{"MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_SMS=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.badServer {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if tc.name == "missing credential" && r.Header.Get("Authorization") == "" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/observations") && r.Method == http.MethodPost:
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": true, "sms": false, "webhooks": false})
				case strings.HasSuffix(r.URL.Path, "/observations/fixture-id") && r.Method == http.MethodDelete:
					deletes.Add(1)
					if tc.cleanupFails {
						w.WriteHeader(http.StatusInternalServerError)
					} else {
						w.WriteHeader(http.StatusNoContent)
					}
				case strings.HasSuffix(r.URL.Path, "/observations/fixture-id"):
					_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": true, "sms": false, "webhooks": false})
				case strings.HasSuffix(r.URL.Path, "/messages/fixture-message"):
					_ = json.NewEncoder(w).Encode(map[string]any{"ID": "fixture-message", "Text": sensitiveBody, "Subject": sensitiveSubject, "To": []map[string]string{{"Address": sensitiveAddress}}})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{"records": []map[string]string{{"kind": "messages", "id": "fixture-message"}}, "next_cursor": ""})
				}
			}))
			defer app.Close()
			report := filepath.Join(t.TempDir(), "report with spaces.xml")
			if err := os.WriteFile(report, []byte("stale passing report"), 0o644); err != nil {
				t.Fatal(err)
			}
			command := assertionCommand(app.URL, environment, correlation, secret, report, tc.env...)
			output, err := command.CombinedOutput()
			if (err == nil) != (tc.want == "pass") {
				t.Fatalf("unexpected exit: %v; output %s", err, output)
			}
			if tc.cleanupFails && (deletes.Load() != 1 || strings.Contains(string(output), "assertions passed")) {
				t.Fatalf("failed cleanup was not reported correctly: deletes=%d, output=%s", deletes.Load(), output)
			}
			if tc.name == "absence check" && deletes.Load() != 1 {
				t.Fatal("successful absence check did not clean up its observation")
			}
			data := checkAssertionReport(t, report, tc.want, tc.label)
			if tc.wantDetail != "" && !bytes.Contains(data, []byte(tc.wantDetail)) {
				t.Fatal("report did not explain the outcome")
			}
			for _, sensitive := range []string{secret, sensitiveBody, sensitiveSubject, sensitiveAddress, correlation, environment, "private-not-present-654321", `bad"<name>`} {
				if bytes.Contains(data, []byte(sensitive)) || bytes.Contains(output, []byte(sensitive)) {
					t.Fatal("report or output disclosed synthetic sensitive data")
				}
			}
		})
	}
}

func assertionCommand(url, environment, correlation, secret, report string, extra ...string) *exec.Cmd {
	command := exec.Command("bash", "../scripts/assert-captures.sh")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "MESSAGEPIT_") {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, "MESSAGEPIT_URL="+url, "MESSAGEPIT_ENVIRONMENT_ID="+environment,
		"MESSAGEPIT_CORRELATION_ID="+correlation, "MESSAGEPIT_TOKEN="+secret, "MESSAGEPIT_WAIT_SECONDS=0", "MESSAGEPIT_JUNIT_REPORT="+report)
	command.Env = append(command.Env, extra...)
	return command
}

func checkAssertionReport(t *testing.T, path, want, label string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("report not written: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("report permissions: %v %v", info, err)
	}
	var result assertionJUnit
	if err := xml.Unmarshal(data, &result); err != nil || len(result.Suites) != 1 || result.Suites[0].Tests != 1 || len(result.Suites[0].Cases) != 1 {
		t.Fatalf("invalid JUnit report: %v", err)
	}
	suite, item := result.Suites[0], result.Suites[0].Cases[0]
	if label != "" && item.Name != label {
		t.Fatalf("unexpected test name %q", item.Name)
	}
	if (want == "pass" && (suite.Failures != 0 || suite.Errors != 0 || item.Failure != nil || item.Error != nil)) ||
		(want == "failure" && (suite.Failures != 1 || suite.Errors != 0 || item.Failure == nil || item.Error != nil)) ||
		(want == "error" && (suite.Failures != 0 || suite.Errors != 1 || item.Failure != nil || item.Error == nil)) {
		t.Fatalf("report did not record %s", want)
	}
	return data
}

func TestCaptureAssertionJUnitReportWriteFailureDoesNotPass(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	for _, when := range []string{"initial", "symlink", "final"} {
		t.Run(when, func(t *testing.T) {
			var requests atomic.Int32
			dir := t.TempDir()
			report := filepath.Join(dir, "report.xml")
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if when == "final" {
					if err := os.Rename(report, report+".pending"); err != nil {
						t.Error(err)
					}
					if err := os.Mkdir(report, 0o700); err != nil {
						t.Error(err)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"records": []map[string]string{{"kind": "messages", "id": "fixture"}}, "next_cursor": ""})
			}))
			defer app.Close()
			if when == "initial" {
				report = filepath.Join(dir, "missing", "report.xml")
			}
			if when == "symlink" {
				target := filepath.Join(dir, "existing.xml")
				if err := os.WriteFile(target, []byte("preserve existing file"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, report); err != nil {
					t.Fatal(err)
				}
			}
			command := assertionCommand(app.URL, "fixture", "fixture", "mpt_synthetic."+strings.Repeat("A", 43), report)
			output, err := command.CombinedOutput()
			if err == nil || strings.Contains(string(output), "assertions passed") || !strings.Contains(string(output), "Unable to write") {
				t.Fatalf("failed report write was not a failure: %v, %s", err, output)
			}
			if when != "final" && requests.Load() != 0 {
				t.Fatal("assertion sent a request before reporting was available")
			}
			if when == "symlink" {
				data, err := os.ReadFile(filepath.Join(dir, "existing.xml"))
				info, linkErr := os.Lstat(report)
				if err != nil || string(data) != "preserve existing file" || linkErr != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatal("reporting modified a symlink target")
				}
			}
			if when == "final" {
				checkAssertionReport(t, report+".pending", "error", "")
			}
			matches, err := filepath.Glob(filepath.Join(dir, ".mim-devlab-junit.*"))
			if err != nil || len(matches) != 0 {
				t.Fatalf("temporary report files left behind: %v %v", matches, err)
			}
		})
	}
}

func TestCaptureAssertionJUnitReportOnTermination(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	for _, tc := range []struct {
		name string
		sig  syscall.Signal
	}{{"interrupt", syscall.SIGINT}, {"terminate", syscall.SIGTERM}, {"kill", syscall.SIGKILL}} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			var once sync.Once
			var deletes atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/observations") && r.Method == http.MethodPost:
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": false, "sms": false, "webhooks": false})
				case strings.HasSuffix(r.URL.Path, "/observations/fixture-id") && r.Method == http.MethodDelete:
					deletes.Add(1)
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/observations/fixture-id"):
					_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-id", "expires_at": 123, "email": false, "sms": false, "webhooks": false})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{"records": []any{}, "next_cursor": ""})
					once.Do(func() { close(started) })
				}
			}))
			defer app.Close()
			report := filepath.Join(t.TempDir(), "report.xml")
			if err := os.WriteFile(report, []byte("stale passing report"), 0o644); err != nil {
				t.Fatal(err)
			}
			command := assertionCommand(app.URL, "fixture", "fixture", "mpt_synthetic."+strings.Repeat("A", 43), report,
				"MESSAGEPIT_EXPECT_EMAILS=0", "MESSAGEPIT_EXPECT_NO_SMS=1", "MESSAGEPIT_WAIT_SECONDS=60", "MESSAGEPIT_JUNIT_NAME=termination-flow")
			var output bytes.Buffer
			command.Stdout, command.Stderr = &output, &output
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = command.Process.Kill() })
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("assertion did not start polling")
			}
			if err := command.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			finished := make(chan error, 1)
			go func() { finished <- command.Wait() }()
			select {
			case err := <-finished:
				if err == nil {
					t.Fatal("terminated assertion succeeded")
				}
				if tc.sig != syscall.SIGKILL {
					exit, ok := err.(*exec.ExitError)
					if !ok || exit.ExitCode() != 128+int(tc.sig) {
						t.Fatalf("unexpected signal exit status: %v", err)
					}
				}
			case <-time.After(5 * time.Second):
				t.Fatal("terminated assertion did not exit")
			}
			checkAssertionReport(t, report, "error", "termination-flow")
			if strings.Contains(output.String(), "assertions passed") {
				t.Fatal("terminated assertion printed success")
			}
			if tc.sig != syscall.SIGKILL && deletes.Load() != 1 {
				t.Fatalf("termination did not clean up observation: %d", deletes.Load())
			}
		})
	}
}
