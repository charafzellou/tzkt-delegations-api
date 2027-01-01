package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	_ "github.com/lib/pq"
)

var (
	// Define Postgres variables
	pg_host, pg_host_is_set         = os.LookupEnv("POSTGRES_HOST")
	pg_port, pg_port_is_set         = os.LookupEnv("POSTGRES_PORT")
	pg_user, pg_user_is_set         = os.LookupEnv("POSTGRES_USERNAME")
	pg_password, pg_password_is_set = os.LookupEnv("POSTGRES_PASSWORD")
	pg_db, pg_db_is_set             = os.LookupEnv("POSTGRES_DB")
)

func connectDatabase() *sql.DB {
	// Connect to the Postgres database
	// url.URL escapes the credentials, so a parse error cannot echo them
	postgresUrl := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(pg_user, pg_password),
		Host:     net.JoinHostPort(pg_host, pg_port),
		Path:     "/" + pg_db,
		RawQuery: "sslmode=disable",
	}
	fmt.Printf("postgresUrl: %s\n", postgresUrl.Redacted())
	db, err := sql.Open("postgres", postgresUrl.String())
	if err != nil {
		log.Fatal(err)
	}
	return db
}

const pageSize = 10000

const pollInterval = 30 * time.Second

var tzktURL = "https://api.tzkt.io"

var httpClient = &http.Client{Timeout: time.Minute}

func initDatabase(db *sql.DB) {
	// The first schema used the operation hash as primary key, which keeps only
	// one delegation per operation group. Its rows have no TzKT id, so set the
	// table aside and index everything again.
	_, err := db.Exec(`DO $$ BEGIN
		IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'delegations' AND column_name = 'hash')
		AND NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'delegations' AND column_name = 'id') THEN
			ALTER TABLE delegations RENAME TO delegations_by_hash;
		END IF;
	END $$`)
	if err != nil {
		log.Fatal("[initDatabase] ", err)
	}

	// Create the delegations table if it doesn't exist
	_, err = db.Exec("CREATE TABLE IF NOT EXISTS delegations (id BIGINT PRIMARY KEY, hash TEXT, level INT, timestamp TIMESTAMP, sender TEXT, delegate TEXT, amount FLOAT, status TEXT)")
	if err != nil {
		log.Fatal("[initDatabase] ", err)
	} else {
		log.Println("[initDatabase]  Table created")
	}
}

// getDelegations returns the next page of delegations after the TzKT id afterID.
func getDelegations(afterID int64) ([]Delegation, error) {
	url := fmt.Sprintf("%s/v1/operations/delegations?sort.asc=id&limit=%d&offset.cr=%d", tzktURL, pageSize, afterID)
	log.Printf("[getDelegations]  URL: %s\n", url)
	response, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	// Print the HTTP Status Code and Status Name
	log.Println("[getDelegations]  HTTP Response Status:", response.StatusCode, http.StatusText(response.StatusCode))
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("TzKT answered %s", response.Status)
	}

	// Read the response body
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}

	// Unmarshal the JSON data
	var delegations []Delegation
	err = json.Unmarshal(body, &delegations)
	return delegations, err
}

func pushDelegations(delegations []Delegation, db *sql.DB) error {
	// One transaction per page: the highest stored id is then a safe place to resume
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, d := range delegations {
		_, err := tx.Exec("INSERT INTO delegations (id, hash, level, timestamp, sender, delegate, amount, status) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (id) DO NOTHING",
			d.Id, d.Hash, d.Level, d.Timestamp, d.Sender.Address, d.NewDelegate.Address, d.Amount, d.Status)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// indexNewDelegations stores everything TzKT has after the last stored delegation.
func indexNewDelegations(db *sql.DB) error {
	var lastID int64
	if err := db.QueryRow("SELECT COALESCE(MAX(id), 0) FROM delegations").Scan(&lastID); err != nil {
		return err
	}

	for {
		delegations, err := getDelegations(lastID)
		if err != nil || len(delegations) == 0 {
			return err
		}
		if err := pushDelegations(delegations, db); err != nil {
			return err
		}
		log.Printf("[indexNewDelegations]  Stored %d delegations\n", len(delegations))
		if len(delegations) < pageSize {
			return nil
		}
		lastID = delegations[len(delegations)-1].Id

		// Sleep for 500 Milliseconds to avoid spamming the API
		time.Sleep(500 * time.Millisecond)
	}
}

func run() {
	// Verify that the required environment variables are set
	if !pg_user_is_set || !pg_host_is_set || !pg_port_is_set || !pg_password_is_set || !pg_db_is_set {
		fmt.Printf("[run] PG_HOST:    \"%s\"  =>  %t\n", pg_host, pg_host_is_set)
		fmt.Printf("[run] PG_PORT:    \"%s\"  =>  %t\n", pg_port, pg_port_is_set)
		fmt.Printf("[run] PG_USER:    \"%s\"  =>  %t\n", pg_user, pg_user_is_set)
		fmt.Printf("[run] PG_DB:      \"%s\"  =>   %t\n", pg_db, pg_db_is_set)
		log.Fatal("[run] Please set the required environment variables")
	}

	// Connect to the database
	db := connectDatabase()
	// Create necessary tables
	initDatabase(db)
	// Close the database connection
	defer db.Close()

	// Copy the history, then keep polling for new delegations
	for {
		if err := indexNewDelegations(db); err != nil {
			log.Println("[run]  Indexing failed, retrying at the next poll:", err)
		}
		time.Sleep(pollInterval)
	}
}

func main() {
	// Run the Indexer to get & push Delegations
	run()
}
