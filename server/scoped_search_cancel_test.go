package server

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

func TestScopedSearchCancelsInFlightQuery(t *testing.T) {
	const childEnv = "MIM_DEVLAB_TEST_SLOW_SEARCH_CHILD"
	if os.Getenv(childEnv) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScopedSearchCancelsInFlightQuery$", "-test.v")
		command.Env = append(os.Environ(), childEnv+"=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated cancellation check failed: %v\n%s", err, output)
		}
		return
	}

	// The override is confined to this subprocess and makes real search SQL slow
	// enough to cancel after authorization, without modifying application code.
	entered := make(chan struct{}, 1)
	var slow atomic.Bool
	if err := sqlite.RegisterScalarFunction("like", 3, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		if slow.Load() {
			select {
			case entered <- struct{}{}:
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
		return int64(1), nil
	}); err != nil {
		t.Fatal(err)
	}
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Cancellation test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	env := envs[0].ID
	for index := range 200 {
		message := []byte(fmt.Sprintf("From: a@example.test\r\nTo: b@example.test\r\nSubject: slow-marker %d\r\n\r\nSynthetic", index))
		if _, err := storage.StoreInEnvironment(ctx, env, &message, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.StoreSMSInEnvironment(ctx, env, "a", "b", "slow-marker", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/slow-marker", "", nil, []byte("synthetic"), "text/plain", ""); err != nil {
			t.Fatal(err)
		}
	}
	router := apiRoutes()
	for _, path := range []string{"messages", "sms", "webhooks", "search"} {
		t.Run(path, func(t *testing.T) {
			for len(entered) > 0 {
				<-entered
			}
			slow.Store(true)
			requestCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+"/"+path+"?query=slow-marker", nil)
			r = r.WithContext(websession.WithPrincipal(requestCtx, websession.Principal{Admin: true}))
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { router.ServeHTTP(w, r); close(done) }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				slow.Store(false)
				cancel()
				<-done
				t.Fatal("the search query did not start")
			}
			cancel()
			timedOut := false
			select {
			case <-done:
			case <-time.After(time.Second):
				timedOut = true
			}
			slow.Store(false)
			if timedOut {
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("search did not finish after the test released it")
				}
				t.Error("search continued after the request was canceled")
			}
			if strings.Contains(w.Body.String(), "slow-marker") {
				t.Error("canceled search returned capture content")
			}
			probe, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			if _, err := storage.StoreSMSInEnvironment(probe, env, "a", "b", "probe", "", ""); err != nil {
				t.Fatalf("database was not released after cancellation: %v", err)
			}
		})
	}
}
