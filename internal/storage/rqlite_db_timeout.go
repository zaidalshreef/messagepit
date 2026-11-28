package storage

import (
	"database/sql"
	"database/sql/driver"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rqlite/gorqlite"
	rqlitedriver "github.com/rqlite/gorqlite/stdlib"
)

const rqliteDevLabDriverName = "rqlite-devlab"

var registerRqliteDevLabDriver sync.Once

// rqliteDBTimeoutTransport appends db_timeout from the request context deadline
// so mid-Raft SQL work is interrupted and transactional batches roll back when
// the caller's deadline fires — client cancel alone does not abort an apply.
type rqliteDBTimeoutTransport struct {
	base http.RoundTripper
}

func (t *rqliteDBTimeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	if req.URL != nil {
		path := req.URL.Path
		if strings.HasSuffix(path, "/db/request") || strings.HasSuffix(path, "/db/execute") {
			if deadline, ok := req.Context().Deadline(); ok {
				remaining := time.Until(deadline)
				if remaining > 0 {
					q := req.URL.Query()
					if q.Get("db_timeout") == "" {
						cloned := req.Clone(req.Context())
						u := *req.URL
						q.Set("db_timeout", remaining.Round(time.Millisecond).String())
						u.RawQuery = q.Encode()
						cloned.URL = &u
						req = cloned
					}
				}
			}
		}
	}
	return base.RoundTrip(req)
}

type rqliteDevLabDriver struct{}

func (d *rqliteDevLabDriver) Open(name string) (driver.Conn, error) {
	client := &http.Client{
		Timeout: gorqliteHTTPClientTimeout(name),
		Transport: &rqliteDBTimeoutTransport{
			base: http.DefaultTransport,
		},
	}
	conn, err := gorqlite.OpenWithClient(name, client)
	if err != nil {
		return nil, err
	}
	return &rqlitedriver.Conn{Connection: conn}, nil
}

// gorqliteHTTPClientTimeout mirrors gorqlite's DSN timeout= (integer seconds),
// defaulting to 10s when unset or invalid.
func gorqliteHTTPClientTimeout(dsn string) time.Duration {
	const defaultTimeout = 10 * time.Second
	u, err := url.Parse(dsn)
	if err != nil {
		return defaultTimeout
	}
	raw := u.Query().Get("timeout")
	if raw == "" {
		return defaultTimeout
	}
	sec, err := strconv.Atoi(raw)
	if err != nil || sec <= 0 {
		return defaultTimeout
	}
	return time.Duration(sec) * time.Second
}

func ensureRqliteDevLabDriver() {
	registerRqliteDevLabDriver.Do(func() {
		sql.Register(rqliteDevLabDriverName, &rqliteDevLabDriver{})
	})
}

// openRqliteDB opens an rqlite connection that injects db_timeout from context
// deadlines on /db/request and /db/execute (mid-Raft apply bound).
func openRqliteDB(dsn string) (*sql.DB, error) {
	ensureRqliteDevLabDriver()
	return sql.Open(rqliteDevLabDriverName, dsn)
}
