package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

// testDatabase returns a connection to an empty schema of TEST_DATABASE_URL.
func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1) // search_path belongs to the connection
	if _, err := db.Exec("DROP SCHEMA IF EXISTS indexer_test CASCADE; CREATE SCHEMA indexer_test; SET search_path TO indexer_test"); err != nil {
		t.Fatal(err)
	}
	return db
}

// fakeTzkt serves the first *available delegations after the offset.cr cursor.
func fakeTzkt(t *testing.T, available *int) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		after, _ := strconv.Atoi(q.Get("offset.cr"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if r.URL.Path != "/v1/operations/delegations" || q.Get("sort.asc") != "id" || limit < 1 {
			t.Errorf("unexpected request %s", r.URL)
		}
		items := []string{}
		for id := after + 1; id <= *available && len(items) < limit; id++ {
			// every delegation belongs to the same operation group
			items = append(items, fmt.Sprintf(`{"id":%d,"hash":"ooGroup","level":1,"timestamp":"2020-01-01T00:00:00Z","sender":{"address":"tz1'quoted"},"amount":5,"status":"applied"}`, id))
		}
		fmt.Fprintf(w, "[%s]", strings.Join(items, ","))
	}))
	original := tzktURL
	tzktURL = server.URL
	t.Cleanup(func() {
		tzktURL = original
		server.Close()
	})
}

func count(t *testing.T, db *sql.DB, table string) (n int) {
	t.Helper()
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func index(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := indexNewDelegations(db); err != nil {
		t.Fatal(err)
	}
}

func TestIndexesEveryDelegationAndOnlyNewOnes(t *testing.T) {
	db := testDatabase(t)
	available := 2
	fakeTzkt(t, &available)
	initDatabase(db)

	index(t, db)
	if n := count(t, db, "delegations"); n != 2 {
		t.Fatalf("two delegations of one operation group: %d rows", n)
	}
	index(t, db)
	available = pageSize + 5 // more than one request
	index(t, db)
	if n := count(t, db, "delegations"); n != pageSize+5 {
		t.Errorf("after later polls: %d rows, want %d", n, pageSize+5)
	}
}

func TestOldTableIsSetAsideAndIndexedAgain(t *testing.T) {
	db := testDatabase(t)
	available := 3
	fakeTzkt(t, &available)
	if _, err := db.Exec("CREATE TABLE delegations (hash TEXT PRIMARY KEY, level INT, timestamp TIMESTAMP, sender TEXT, delegate TEXT, amount FLOAT, status TEXT); INSERT INTO delegations (hash) VALUES ('ooGroup')"); err != nil {
		t.Fatal(err)
	}

	initDatabase(db)
	initDatabase(db) // a restart must not move the new table away
	index(t, db)

	if n := count(t, db, "delegations"); n != 3 {
		t.Errorf("new table has %d rows, want 3", n)
	}
	if n := count(t, db, "delegations_by_hash"); n != 1 {
		t.Errorf("old table has %d rows, want it kept with 1", n)
	}
}
