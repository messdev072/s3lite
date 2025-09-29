package main

import (
	"log"
	"net/http"
	"os"
	"s3lite/internal/api"
	"s3lite/internal/db"
	"s3lite/internal/storage"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq" // PostgreSQL driver
)

func main() {
	if err := godotenv.Load(".env"); err != nil {
		panic(err)
	}
	// Check if PostgreSQL DSN is provided, otherwise use memory store
	dns := os.Getenv("POSTGRES_DSN")

	var store db.MetadataStore

	if dns != "" {
		log.Println("Using PostgreSQL store")
		pgStore, pgErr := db.NewPostgresStore(dns)
		if pgErr != nil {
			log.Fatalf("failed to connect to Postgres: %v", pgErr)
		}
		store = pgStore
	} else {
		log.Println("Using memory store (data will not persist)")
		store = db.NewMemoryStore()
	}
	backend := storage.NewLocalBackend("./data")
	srv := api.NewServer(store, backend, []byte("supersecretkey"))

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", srv.Routes()))
}
