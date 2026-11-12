package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedCIDImagePreviewValidatesAndScopesContent(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "CID image test")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://id.example", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("synthetic project has no environment")
		}
		environments = append(environments, envs[0].ID)
	}
	storePart := func(contentType, cid string, content []byte) (string, string) {
		t.Helper()
		contentID := ""
		if cid != "" {
			contentID = "Content-ID: <" + cid + ">\r\n"
		}
		message := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: CID fixture\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; boundary=B\r\n\r\n--B\r\nContent-Type: text/html\r\n\r\n<img src=\"cid:logo@example.test\">\r\n--B\r\nContent-Type: %s; name=fixture.bin\r\nContent-Disposition: inline; filename=fixture.bin\r\n%sContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--B--\r\n", contentType, contentID, base64.StdEncoding.EncodeToString(content)))
		id, err := storage.StoreInEnvironment(ctx, environments[0], &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := storage.ReadMessage(id)
		if err != nil {
			t.Fatal(err)
		}
		parts := append(stored.Inline, stored.Attachments...)
		if len(parts) != 1 {
			t.Fatalf("fixture has %d parts", len(parts))
		}
		return id, parts[0].PartID
	}
	gif, err := base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")
	if err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRi4AAABXRUJQVlA4WAoAAAAAAAAAAwAAAwAAVlA4TA8AAAAvA8AAAAcQ/Y/+ByKi/wEA")
	if err != nil {
		t.Fatal(err)
	}
	animatedWebP := bytes.Clone(webp)
	animatedWebP[20] |= 2
	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	hugePixels := append([]byte(nil), pngBuffer.Bytes()...)
	binary.BigEndian.PutUint32(hugePixels[16:20], 100_000)
	binary.BigEndian.PutUint32(hugePixels[20:24], 100_000)
	binary.BigEndian.PutUint32(hugePixels[29:33], crc32.ChecksumIEEE(hugePixels[12:29]))
	large := append(append([]byte(nil), gif...), make([]byte, 2<<20)...)
	validID, validPart := storePart("image/gif", "logo@example.test", gif)
	webpID, webpPart := storePart("image/webp", "webp@example.test", webp)
	animatedID, animatedPart := storePart("image/webp", "animated@example.test", animatedWebP)
	spoofID, spoofPart := storePart("image/png", "spoof@example.test", []byte("<svg onload=alert(1)></svg>"))
	hugeID, hugePart := storePart("image/png", "huge@example.test", hugePixels)
	largeID, largePart := storePart("image/gif", "large@example.test", large)
	plainID, plainPart := storePart("image/gif", "", gif)
	router := apiRoutes()
	request := func(environment, id, part, subject string) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/v1/environments/" + environment + "/messages/" + id + "/part/" + part + "/preview"
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	valid := request(environments[0], validID, validPart, viewer)
	disposition, _, err := mime.ParseMediaType(valid.Header().Get("Content-Disposition"))
	if valid.Code != http.StatusOK || err != nil || disposition != "attachment" || valid.Header().Get("Content-Type") != "image/gif" || valid.Header().Get("X-Content-Type-Options") != "nosniff" || valid.Header().Get("Cache-Control") != "no-store" || !strings.Contains(valid.Header().Get("Content-Security-Policy"), "sandbox") || !bytes.Equal(valid.Body.Bytes(), gif) {
		t.Fatalf("valid image preview response: status=%d", valid.Code)
	}
	validWebP := request(environments[0], webpID, webpPart, viewer)
	if validWebP.Code != http.StatusOK || validWebP.Header().Get("Content-Type") != "image/webp" || !bytes.Equal(validWebP.Body.Bytes(), webp) {
		t.Fatalf("valid WebP preview response: status=%d", validWebP.Code)
	}
	for _, tc := range []struct {
		name, environment, id, part, subject string
		status                               int
	}{
		{"spoofed SVG", environments[0], spoofID, spoofPart, viewer, http.StatusUnsupportedMediaType},
		{"malformed animated WebP", environments[0], animatedID, animatedPart, viewer, http.StatusUnsupportedMediaType},
		{"oversized dimensions", environments[0], hugeID, hugePart, viewer, http.StatusUnsupportedMediaType},
		{"oversized bytes", environments[0], largeID, largePart, viewer, http.StatusRequestEntityTooLarge},
		{"no content ID", environments[0], plainID, plainPart, viewer, http.StatusNotFound},
		{"ungranted viewer", environments[0], validID, validPart, "outsider", http.StatusNotFound},
		{"wrong environment", environments[1], validID, validPart, viewer, http.StatusNotFound},
		{"latest shortcut", environments[0], "latest", validPart, viewer, http.StatusNotFound},
		{"missing part", environments[0], validID, "999", viewer, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request(tc.environment, tc.id, tc.part, tc.subject)
			if response.Code != tc.status || bytes.Contains(response.Body.Bytes(), gif) {
				t.Fatalf("preview status=%d, want %d", response.Code, tc.status)
			}
		})
	}
}
