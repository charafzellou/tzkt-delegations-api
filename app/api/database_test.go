package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log"
	"os"
	"strings"
	"testing"
)

func TestConnectDatabaseDoesNotLogPassword(t *testing.T) {
	raw := make([]byte, 12)
	rand.Read(raw)
	secret := hex.EncodeToString(raw)
	pg_user, pg_host, pg_port, pg_db = "appuser", "127.0.0.1", "1", "delegations"
	// characters that are not valid in a URL unless escaped
	pg_password = secret + " /?#@:%"

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	var logs bytes.Buffer
	os.Stdout = w
	log.SetOutput(&logs)
	db := connectDatabase()
	pingErr := db.Ping() // nothing listens on port 1
	os.Stdout = stdout
	log.SetOutput(os.Stderr)
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	if pingErr == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(string(out)+logs.String()+pingErr.Error(), secret) {
		t.Error("the password appears in the output")
	}
	if !strings.Contains(pingErr.Error(), "connect") {
		t.Errorf("the connection URL was not understood: %v", strings.ReplaceAll(pingErr.Error(), secret, "***"))
	}
}
