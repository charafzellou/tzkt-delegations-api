package main

import (
	"database/sql"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	_ "github.com/lib/pq"
)

var (
	// Define API port
	api_port, api_port_is_set = os.LookupEnv("API_PORT")

	// Define Postgres variables
	pg_host, pg_host_is_set         = os.LookupEnv("POSTGRES_HOST")
	pg_port, pg_port_is_set         = os.LookupEnv("POSTGRES_PORT")
	pg_user, pg_user_is_set         = os.LookupEnv("POSTGRES_USERNAME")
	pg_password, pg_password_is_set = os.LookupEnv("POSTGRES_PASSWORD")
	pg_db, pg_db_is_set             = os.LookupEnv("POSTGRES_DB")
)

var yearPattern = regexp.MustCompile(`^[0-9]{4}$`)

func setLogFile() *os.File {
	// the directory is not tracked, so a fresh clone does not have it
	if err := os.MkdirAll("./logs", 0755); err != nil {
		log.Fatalf("error creating log directory: %v", err)
	}
	log_file, err := os.OpenFile("./logs/"+time.Now().String()+".log", os.O_RDWR|os.O_CREATE|os.O_APPEND, 0666)
	if err != nil {
		log.Fatalf("error opening log file: %v", err)
	}
	return log_file
}

func startApiServer(db *sql.DB) {
	app := newApp(db)

	// Listen on port 3000
	listenerAddress := fmt.Sprintf(":%s", api_port)
	log.Printf("Listening on %s\n", listenerAddress)
	log.Fatal(app.Listen(listenerAddress))
}

func newApp(db *sql.DB) *fiber.App {
	app := fiber.New(config)
	app.Use(recover.New(recover_config))
	app.Use(logger.New(logger_config))

	// Create a "/xtz" endpoint group
	v1 := app.Group("/xtz")

	// Bind endpoints to handlers
	v1.Get("/delegations", func(c *fiber.Ctx) error {
		params := c.Queries()
		log.Printf("Params: %v\n", params)
		log.Printf("params[\"year\"]: %v\n", params["year"])
		if year := params["year"]; year != "" && !yearPattern.MatchString(year) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "year must be four digits (YYYY)"})
		}
		delegations, err := streamDelegations(db, params["year"])
		if err != nil {
			log.Printf("Error: %v\n", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "could not read delegations"})
		}
		return c.JSON(Response{Data: delegations})
	})

	// Setup static files
	app.Static("/", "./frontend/public")

	// Handle 404 : not found
	app.Use(func(c *fiber.Ctx) error {
		return c.Status(404).SendFile("./frontend/public/404.html")
	})

	return app
}

func streamDelegations(db *sql.DB, requested_year string) ([]DelegationApi, error) {
	// Create a slice of DelegationApi
	delegations := []DelegationApi{}

	var rows *sql.Rows
	var err error
	// Query the database
	if requested_year == "" {
		rows, err = db.Query("SELECT timestamp, amount, sender, level FROM delegations ORDER BY timestamp DESC")
	} else {
		rows, err = db.Query("SELECT timestamp, amount, sender, level FROM delegations WHERE EXTRACT(YEAR FROM timestamp) = $1 ORDER BY timestamp DESC", requested_year)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Iterate over the rows
	for rows.Next() {
		var delegation DelegationApi
		err := rows.Scan(&delegation.Timestamp, &delegation.Amount, &delegation.Delegator, &delegation.Block)
		if err != nil {
			return nil, err
		}
		delegations = append(delegations, delegation)
	}
	err = rows.Err()
	if err != nil {
		return nil, err
	}

	return delegations, nil
}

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

func run() {
	// Verify that the required environment variables are set
	if !pg_user_is_set || !pg_host_is_set || !pg_port_is_set || !pg_password_is_set || !pg_db_is_set {
		log.Printf("[run]  PG_HOST: \"%s\" => %t\n", pg_host, pg_host_is_set)
		log.Printf("[run]  PG_PORT: \"%s\" => %t\n", pg_port, pg_port_is_set)
		log.Printf("[run]  PG_USER: \"%s\" => %t\n", pg_user, pg_user_is_set)
		log.Printf("[run]  PG_DB: \"%s\" => %t\n", pg_db, pg_db_is_set)
		log.Fatal("[run]  Please set the required environment variables")
	}

	// Set the API port to default as 3000 if not set
	if !api_port_is_set {
		api_port = "3000"
		log.Printf("[run]  API_PORT: \"%s\" => %t\n", api_port, api_port_is_set)
	}

	// Connect to the database
	db := connectDatabase()
	// Set the log file for the API server
	logFile := setLogFile()
	// Start the API server
	startApiServer(db)

	defer logFile.Close()
	defer db.Close()
}

func main() {
	// Run the application
	run()
}
