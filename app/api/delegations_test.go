package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// recorder is a database that returns no rows and remembers the queries.
type recorder struct {
	queries []string
	fail    bool
}

func (r *recorder) Connect(context.Context) (driver.Conn, error) { return r, nil }
func (r *recorder) Driver() driver.Driver                        { return nil }
func (r *recorder) Close() error                                 { return nil }
func (r *recorder) Begin() (driver.Tx, error)                    { return nil, errors.New("unused") }
func (r *recorder) Prepare(query string) (driver.Stmt, error) {
	r.queries = append(r.queries, query)
	if r.fail {
		return nil, errors.New("database unavailable")
	}
	return emptyStmt{}, nil
}

type emptyStmt struct{}

func (emptyStmt) Close() error                               { return nil }
func (emptyStmt) NumInput() int                              { return -1 }
func (emptyStmt) Exec([]driver.Value) (driver.Result, error) { return nil, errors.New("unused") }
func (emptyStmt) Query([]driver.Value) (driver.Rows, error)  { return emptyRows{}, nil }

type emptyRows struct{}

func (emptyRows) Columns() []string         { return []string{"timestamp", "amount", "sender", "level"} }
func (emptyRows) Close() error              { return nil }
func (emptyRows) Next([]driver.Value) error { return io.EOF }

func get(t *testing.T, db *recorder, target string) int {
	t.Helper()
	response, err := newApp(sql.OpenDB(db)).Test(httptest.NewRequest(http.MethodGet, target, nil))
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode
}

func TestBadYearReturns400(t *testing.T) {
	db := &recorder{}
	for _, year := range []string{"abc", "20", "20190", "-201", "2019%20or%201=1"} {
		if status := get(t, db, "/xtz/delegations?year="+year); status != http.StatusBadRequest {
			t.Errorf("year=%s: status %d, want 400", year, status)
		}
	}
	if len(db.queries) != 0 {
		t.Errorf("a bad year reached the database: %v", db.queries)
	}
}

func TestDelegationsAreListedNewestFirst(t *testing.T) {
	for _, target := range []string{"/xtz/delegations", "/xtz/delegations?year=2019"} {
		db := &recorder{}
		if status := get(t, db, target); status != http.StatusOK {
			t.Fatalf("%s: status %d", target, status)
		}
		if len(db.queries) != 1 || !strings.HasSuffix(db.queries[0], "ORDER BY timestamp DESC") {
			t.Errorf("%s: queries = %q, want one ordered newest first", target, db.queries)
		}
	}
}

func TestDatabaseErrorReturns500(t *testing.T) {
	if status := get(t, &recorder{fail: true}, "/xtz/delegations"); status != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", status)
	}
}
