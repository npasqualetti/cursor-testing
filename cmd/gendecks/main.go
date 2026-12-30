// Command gendecks refreshes the event deck snapshot bundled into the executable.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"riftboundbulksorter/internal/decks"
)

func main() {
	client := &http.Client{Timeout: 40 * time.Second}
	list, err := decks.Fetch(context.Background(), client)
	if err != nil {
		log.Fatal(err)
	}
	data, err := json.Marshal(list)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("internal/decks/decks.json", data, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %d decks", len(list))
}
