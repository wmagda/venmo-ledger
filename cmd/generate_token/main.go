// generate_token runs the Gmail OAuth flow to create token.json.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gm "google.golang.org/api/gmail/v1"
)

func main() {
	credPath := os.Getenv("GMAIL_CREDENTIALS")
	if credPath == "" {
		credPath = "credentials.json"
	}
	tokPath := os.Getenv("GMAIL_TOKEN")
	if tokPath == "" {
		tokPath = "token.json"
	}

	credB, err := os.ReadFile(credPath)
	if err != nil {
		log.Fatalf("read %s: %v", credPath, err)
	}

	config, err := google.ConfigFromJSON(credB, gm.GmailReadonlyScope)
	if err != nil {
		log.Fatalf("parse credentials: %v", err)
	}

	authURL := config.AuthCodeURL("state-token", oauth2.AccessTypeOffline)
	fmt.Printf("Go to the following link in your browser:\n\n%s\n\n", authURL)
	fmt.Print("Enter the authorization code: ")

	var code string
	if _, err := fmt.Scan(&code); err != nil {
		log.Fatalf("read code: %v", err)
	}

	tok, err := config.Exchange(context.Background(), code)
	if err != nil {
		log.Fatalf("exchange token: %v", err)
	}

	b, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		log.Fatalf("marshal token: %v", err)
	}
	if err := os.WriteFile(tokPath, b, 0600); err != nil {
		log.Fatalf("write %s: %v", tokPath, err)
	}
	fmt.Printf("\nToken saved to %s\n", tokPath)
}
