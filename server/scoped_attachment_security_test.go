package server

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedActiveAttachmentIsDownloadedWithoutContentSniffing(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Attachment security")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, subject = "https://id.example", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, subject); err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, issuer, subject, access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("project fixture has no default environment")
	}
	message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic attachment\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n--fixture\r\nContent-Type: text/plain\r\n\r\nmessage\r\n--fixture\r\nContent-Type: text/html\r\nContent-Disposition: attachment; filename*=iso-8859-1''payl%F6ad.html\r\n\r\n<html><body>synthetic active content</body></html>\r\n--fixture--\r\n")
	id, err := storage.StoreInEnvironment(ctx, envs[0].ID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := storage.ReadMessage(id)
	if err != nil || len(stored.Attachments) != 1 {
		t.Fatal("synthetic attachment was not stored")
	}
	part := stored.Attachments[0].PartID
	router := apiRoutes()
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	scoped := request("/api/v1/environments/" + envs[0].ID + "/messages/" + id + "/part/" + part)
	disposition, params, err := mime.ParseMediaType(scoped.Header().Get("Content-Disposition"))
	if scoped.Code != http.StatusOK || err != nil || disposition != "attachment" || params["filename"] != url.PathEscape("paylöad.html") || scoped.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(scoped.Body.String(), "synthetic active content") {
		t.Fatalf("scoped attachment was not served as a protected download: status=%d disposition=%q", scoped.Code, scoped.Header().Get("Content-Disposition"))
	}
	raw := request("/api/v1/environments/" + envs[0].ID + "/messages/" + id + "/raw?dl=1")
	rawDisposition, _, err := mime.ParseMediaType(raw.Header().Get("Content-Disposition"))
	if raw.Code != http.StatusOK || err != nil || rawDisposition != "attachment" || raw.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("scoped raw email was not served as a protected download: status=%d disposition=%q", raw.Code, raw.Header().Get("Content-Disposition"))
	}
	legacy := request("/api/v1/message/" + id + "/part/" + part)
	legacyDisposition, _, err := mime.ParseMediaType(legacy.Header().Get("Content-Disposition"))
	if legacy.Code != http.StatusOK || err != nil || legacyDisposition != "inline" {
		t.Fatal("legacy standalone attachment behavior changed")
	}
	if legacy.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'; style-src 'unsafe-inline'" || legacy.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("legacy inline attachment lacks a restrictive content policy")
	}

	// A decoded filename must not be able to inject a response header.
	malicious := bytes.Replace(message, []byte("payl%F6ad.html"), []byte("file%0D%0AX-Injected%3Ayes.html"), 1)
	maliciousID, err := storage.StoreInEnvironment(ctx, envs[0].ID, &malicious, nil)
	if err != nil {
		t.Fatal(err)
	}
	maliciousMessage, err := storage.ReadMessage(maliciousID)
	if err != nil || len(maliciousMessage.Attachments) != 1 {
		t.Fatal("encoded attachment fixture was not stored")
	}
	maliciousPart := maliciousMessage.Attachments[0].PartID
	response := request("/api/v1/environments/" + envs[0].ID + "/messages/" + maliciousID + "/part/" + maliciousPart)
	header := response.Header().Get("Content-Disposition")
	_, filename, err := mime.ParseMediaType(header)
	if response.Code != http.StatusOK || err != nil || filename["filename"] != url.PathEscape("file\r\nX-Injected:yes.html") || strings.ContainsAny(header, "\r\n") || response.Header().Get("X-Injected") != "" {
		t.Fatalf("encoded filename was not safely escaped: status=%d disposition=%q", response.Code, header)
	}

	inline := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Inline file\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; boundary=inline-fixture\r\n\r\n--inline-fixture\r\nContent-Type: text/html\r\n\r\n<img src=\"cid:logo@example.test\">\r\n--inline-fixture\r\nContent-Type: image/gif; name=logo.gif\r\nContent-Disposition: inline; filename=logo.gif\r\nContent-ID: <logo@example.test>\r\nContent-Transfer-Encoding: base64\r\n\r\nR0lGODlh\r\n--inline-fixture--\r\n")
	inlineID, err := storage.StoreInEnvironment(ctx, envs[0].ID, &inline, nil)
	if err != nil {
		t.Fatal(err)
	}
	inlineMessage, err := storage.ReadMessage(inlineID)
	if err != nil || len(inlineMessage.Inline) != 1 {
		t.Fatal("inline fixture was not stored")
	}
	inlinePath := "/api/v1/environments/" + envs[0].ID + "/messages/" + inlineID + "/part/" + inlineMessage.Inline[0].PartID
	inlineResponse := request(inlinePath)
	inlineDisposition, inlineFilename, err := mime.ParseMediaType(inlineResponse.Header().Get("Content-Disposition"))
	if inlineResponse.Code != http.StatusOK || err != nil || inlineDisposition != "attachment" || inlineFilename["filename"] != "logo.gif" || inlineResponse.Header().Get("X-Content-Type-Options") != "nosniff" || inlineResponse.Body.String() != "GIF89a" {
		t.Fatalf("inline part was not served as a protected download: status=%d", inlineResponse.Code)
	}
	outsider := httptest.NewRequest(http.MethodGet, inlinePath, nil)
	outsider = outsider.WithContext(websession.WithPrincipal(outsider.Context(), websession.Principal{Issuer: issuer, Subject: "outsider"}))
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, outsider)
	if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), "GIF89a") {
		t.Fatalf("ungranted user received inline content: status=%d", denied.Code)
	}
}
