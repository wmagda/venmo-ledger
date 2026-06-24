// Backfill: process ALL Venmo emails from Jan 1 2026 to today, month by month.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gm "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"

	"github.com/wmagda/venmo-ledger/internal/venmo"
)

func main() {
	_ = godotenv.Load()

	// DB
	dsn := os.Getenv("DATABASE_URL")
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer pool.Close()

	// Gmail
	credB, err := os.ReadFile(os.Getenv("GMAIL_CREDENTIALS"))
	if err != nil {
		log.Fatalf("read credentials: %v", err)
	}
	config, err := google.ConfigFromJSON(credB, gm.GmailReadonlyScope)
	if err != nil {
		log.Fatalf("parse credentials: %v", err)
	}
	tokB, err := os.ReadFile(os.Getenv("GMAIL_TOKEN"))
	if err != nil {
		log.Fatalf("read token: %v", err)
	}
	var tok oauth2.Token
	json.Unmarshal(tokB, &tok)
	tokenSrc := config.TokenSource(context.Background(), &tok)

	svc, err := gm.NewService(context.Background(), option.WithTokenSource(tokenSrc))
	if err != nil {
		log.Fatalf("new gmail: %v", err)
	}

	parser := venmo.New()
	now := time.Now()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var totalIngested, totalSkipped, totalErrors int

	// Process month by month
	for m := start; m.Before(now); m = m.AddDate(0, 1, 0) {
		monthStart := m
		monthEnd := m.AddDate(0, 1, 0)
		if monthEnd.After(now) {
			monthEnd = now
		}

		fmt.Printf("\n=== %s ===\n", monthStart.Format("January 2006"))

		// Paginate through ALL results for this month
		var pageToken string
		monthIngested, monthSkipped, monthErrors := 0, 0, 0

		for {
			query := fmt.Sprintf("from:venmo@venmo.com after:%d before:%d", monthStart.Unix(), monthEnd.Unix())
			call := svc.Users.Messages.List("me").Q(query).MaxResults(100)
			if pageToken != "" {
				call = call.PageToken(pageToken)
			}

			resp, err := call.Do()
			if err != nil {
				log.Printf("[%s] list error: %v", monthStart.Format("Jan"), err)
				monthErrors++
				break
			}

			if len(resp.Messages) == 0 {
				fmt.Printf("  0 emails\n")
				break
			}

			fmt.Printf("  %d email(s) to process", len(resp.Messages))

			for _, meta := range resp.Messages {
				// Check if already processed
				var n int
				pool.QueryRow(context.Background(),
					`select count(*) from raw_emails where gmail_message_id = $1`, meta.Id).Scan(&n)
				if n > 0 {
					continue
				}

				// Fetch full message with timeout
				fetchCtx, fetchCancel := context.WithTimeout(context.Background(), 15*time.Second)
				msg, err := svc.Users.Messages.Get("me", meta.Id).Format("full").Context(fetchCtx).Do()
				fetchCancel()
				if err != nil {
					log.Printf("  fetch %s error: %v", meta.Id, err)
					monthErrors++
					continue
				}

				subj := findHeader(msg.Payload.Headers, "Subject")
				from := findHeader(msg.Payload.Headers, "From")
				body := extractHTMLBody(msg.Payload)

				result, ok := parser.Classify(subj, from, body)
				if !ok {
					pool.Exec(context.Background(),
						`insert into raw_emails (gmail_message_id, subject, sender, body, skipped, skip_reason, received_at)
						 values ($1,$2,$3,$4,true,$5,now()) on conflict (gmail_message_id) do nothing`,
						meta.Id, subj, from, body, "not a payment notification")
					monthSkipped++
					continue
				}

				// Insert transaction + raw_email
				tx, err := pool.Begin(context.Background())
				if err != nil {
					log.Printf("  tx begin: %v", err)
					monthErrors++
					continue
				}

				var txnID string
				err = tx.QueryRow(context.Background(), `
					insert into transactions (venmo_txn_id, txn_type, amount, counterparty, venmo_handle, note, txn_date, gmail_message_id)
					values ($1,$2,$3,$4,$5,$6,$7,$8) returning id
				`,
					sOrNil(result.VenmoTxnID), string(result.TxnType), result.Amount,
					result.Counterparty, sOrNil(result.VenmoHandle), sOrNil(venmo.CleanNote(result.Note)),
					result.TxnDate, meta.Id,
				).Scan(&txnID)
				if err != nil {
					tx.Rollback(context.Background())
					log.Printf("  insert txn %s: %v", meta.Id, err)
					monthErrors++
					continue
				}

				_, err = tx.Exec(context.Background(), `
					insert into raw_emails (gmail_message_id, transaction_id, subject, sender, body, skipped, received_at)
					values ($1,$2,$3,$4,$5,false,now()) on conflict (gmail_message_id) do nothing
				`, meta.Id, txnID, subj, from, body)
				if err != nil {
					tx.Rollback(context.Background())
					log.Printf("  insert raw %s: %v", meta.Id, err)
					monthErrors++
					continue
				}

				tx.Commit(context.Background())
				monthIngested++
			}

			fmt.Printf(" → %d ingested, %d skipped, %d errors\n", monthIngested, monthSkipped, monthErrors)

			if resp.NextPageToken == "" {
				break
			}
			pageToken = resp.NextPageToken
		}

		totalIngested += monthIngested
		totalSkipped += monthSkipped
		totalErrors += monthErrors
	}

	fmt.Printf("\n=== BACKFILL COMPLETE ===\n")
	fmt.Printf("Total: %d ingested, %d skipped, %d errors\n", totalIngested, totalSkipped, totalErrors)
}

func findHeader(headers []*gm.MessagePartHeader, name string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func extractHTMLBody(part *gm.MessagePart) string {
	if part.MimeType == "text/html" && part.Body != nil && part.Body.Data != "" {
		b, _ := base64.URLEncoding.DecodeString(part.Body.Data)
		return string(b)
	}
	for _, child := range part.Parts {
		if s := extractHTMLBody(child); s != "" {
			return s
		}
	}
	return ""
}

func sOrNil(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}
