// Command gencatalog refreshes the card snapshot bundled into the executable.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"riftboundbulksorter/internal/catalog"
)

func main() {
	client := &http.Client{Timeout: 30 * time.Second}
	c, err := catalog.Fetch(context.Background(), client, catalog.DefaultSource)
	if err != nil {
		log.Fatal(err)
	}
	data, err := json.Marshal(c)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("internal/catalog/cards.json", data, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %d sets and %d cards", len(c.Sets), len(c.Cards))
}
