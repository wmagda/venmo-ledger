package gmailsvc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gm "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"

	"github.com/wmagda/venmo-ledger/internal/db"
	"github.com/wmagda/venmo-ledger/internal/venmo"
)

func envDuration(key string, def time.Duration) time.Duration {
	s := os.Getenv(key)
	if s == "" {
		return def
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	if sec, err := strconv.Atoi(s); err == nil && sec > 0 {
		return time.Duration(sec) * time.Second
	}
	return def
}

// Service wraps the Gmail polling loop.
type Service struct {
	pool         *db.Pool
	parser       *venmo.Parser
	gmailSvc     *gm.Service
	selfEmail    string
	pollInterval time.Duration
	initialLookback time.Duration
	stopCh       chan struct{}
	lastPoll     time.Time
}

// NewPollingService creates the Gmail watcher.
func NewPollingService(pool *db.Pool, parser *venmo.Parser) *Service {
	selfEmail := strings.ToLower(strings.TrimSpace(os.Getenv("GMAIL_USER_EMAIL")))

	var gmailSvc *gm.Service
	var err error
	if os.Getenv("GMAIL_CREDENTIALS") != "" && os.Getenv("GMAIL_TOKEN") != "" {
		gmailSvc, err = newGmailService(context.Background())
		if err != nil {
			log.Printf("[gmail] WARNING: could not init Gmail API: %v", err)
			log.Println("[gmail] polling disabled — use cmd/process-email for testing")
		}
	} else {
		log.Println("[gmail] GMAIL_CREDENTIALS/GMAIL_TOKEN not set — polling disabled")
	}

	return &Service{
		pool:         pool,
		parser:       parser,
		gmailSvc:     gmailSvc,
		selfEmail:    selfEmail,
		pollInterval: envDuration("GMAIL_POLL_INTERVAL", 2*time.Minute),
		initialLookback: envDuration("GMAIL_INITIAL_LOOKBACK", 24*time.Hour),
		stopCh:       make(chan struct{}),
		lastPoll:     time.Now(),
	}
}

func newGmailService(ctx context.Context) (*gm.Service, error) {
	credPath := os.Getenv("GMAIL_CREDENTIALS")
	tokPath := os.Getenv("GMAIL_TOKEN")

	credB, err := os.ReadFile(credPath)
	if err != nil {
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	config, err := google.ConfigFromJSON(credB, gm.GmailReadonlyScope)
	if err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}

	tokB, err := os.ReadFile(tokPath)
	if err != nil {
		return nil, fmt.Errorf("read token: %w", err)
	}
	var tok oauth2.Token
	if err := parseTokenJSON(tokB, &tok); err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}
	tokenSrc := config.TokenSource(ctx, &tok)

	svc, err := gm.NewService(ctx, option.WithTokenSource(tokenSrc))
	if err != nil {
		return nil, fmt.Errorf("new gmail service: %w", err)
	}
	return svc, nil
}

func parseTokenJSON(data []byte, tok *oauth2.Token) error {
	// Simple JSON unmarshal
	return json.Unmarshal(data, tok)
}

// Start kicks off the polling goroutine.
func (s *Service) Start() {
	if s.gmailSvc == nil {
		log.Println("[gmail] polling not started (no Gmail API client)")
		return
	}
	go s.loop()
}

func (s *Service) loop() {
	log.Printf("[gmail] first poll: looking back %s", s.initialLookback)
	_ = s.pollOnce()

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	log.Printf("[gmail] polling every %s (window=%s) for %s", s.pollInterval, s.initialLookback, s.selfEmail)

	for {
		select {
		case <-ticker.C:
			_ = s.pollOnce()
		case <-s.stopCh:
			log.Println("[gmail] polling stopped")
			return
		}
	}
}

// PollOnce does a single poll. Exported for testing.
func (s *Service) PollOnce() error {
	return s.pollOnce()
}

func (s *Service) pollOnce() error {
	// Always search a fixed lookback window instead of an incremental watermark:
	// Gmail's search index (after:) can lag behind real-time delivery, and any
	// transient DB error on an earlier poll must be retried on subsequent polls.
	since := time.Now().Add(-s.initialLookback)
	query := fmt.Sprintf("from:venmo@venmo.com after:%d", since.Unix())

	var allMessages []*gm.Message
	var pageToken string
	for {
		call := s.gmailSvc.Users.Messages.List(s.selfEmail).Q(query).MaxResults(100)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		resp, err := call.Do()
		if err != nil {
			return fmt.Errorf("list messages: %w", err)
		}
		allMessages = append(allMessages, resp.Messages...)
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}

	if len(allMessages) == 0 {
		log.Printf("[gmail] poll: 0 Venmo emails in window (since %s)", since.Format(time.RFC3339))
		return nil
	}

	var processed, ingested, skipped, errors int

	for _, msgMeta := range allMessages {
		existing, err := s.lookupMessage(msgMeta.Id)
		if err != nil {
			log.Printf("[gmail] lookup msg=%s: %v", msgMeta.Id, err)
			errors++
			continue
		}
		if existing {
			processed++
			continue
		}

		msg, err := s.gmailSvc.Users.Messages.Get(s.selfEmail, msgMeta.Id).Format("full").Do()
		if err != nil {
			log.Printf("[gmail] fetch msg=%s: %v", msgMeta.Id, err)
			errors++
			continue
		}

		subj := findHeader(msg.Payload.Headers, "Subject")
		from := findHeader(msg.Payload.Headers, "From")
		date := parseDateHeader(findHeader(msg.Payload.Headers, "Date"))
		htmlBody := extractHTMLBody(msg.Payload)

		result, ok := s.parser.Classify(subj, from, htmlBody)
		if !ok {
			log.Printf("[gmail] skipped msg=%s subj=%q (not a payment notification)", msgMeta.Id, subj)
			s.recordSkipped(msgMeta.Id, subj, from, htmlBody, date, "not a payment notification")
			skipped++
			continue
		}

		err = s.recordTransaction(msgMeta.Id, subj, from, htmlBody, date, result)
		if err != nil {
			log.Printf("[gmail] save error msg=%s: %v", msgMeta.Id, err)
			errors++
			continue
		}

		ingested++
		log.Printf("[gmail] ingested msg=%s %s paid $%.2f note=%q txn_id=%s",
			msgMeta.Id, result.Counterparty, result.Amount, result.Note, result.VenmoTxnID)
	}

	if ingested > 0 || skipped > 0 || errors > 0 {
		log.Printf("[gmail] poll complete: %d fetched (%d already known), %d ingested, %d skipped, %d errors (since=%s)",
			len(allMessages), processed, ingested, skipped, errors, since.Format(time.RFC3339))
	}
	return nil
}

func (s *Service) lookupMessage(gmailMsgID string) (bool, error) {
	var n int
	err := s.pool.Pool.QueryRow(context.Background(),
		`select count(*) from raw_emails where gmail_message_id = $1`, gmailMsgID).Scan(&n)
	return n > 0, err
}

func (s *Service) recordSkipped(gmailMsgID, subject, from, body string, receivedAt time.Time, reason string) {
	_, err := s.pool.Pool.Exec(context.Background(), `
		insert into raw_emails (gmail_message_id, subject, sender, body, skipped, skip_reason, received_at)
		values ($1, $2, $3, $4, true, $5, $6)
		on conflict (gmail_message_id) do nothing
	`, gmailMsgID, subject, from, body, reason, receivedAt)
	if err != nil {
		log.Printf("[gmail] recordSkipped error: %v", err)
	}
}

func (s *Service) recordTransaction(gmailMsgID, subject, from, body string, receivedAt time.Time, r *venmo.ClassifyResult) error {
	tx, err := s.pool.Pool.Begin(context.Background())
	if err != nil {
		return fmt.Errorf("tx begin: %w", err)
	}
	defer tx.Rollback(context.Background())

	txnDate := r.TxnDate
	if txnDate.IsZero() {
		txnDate = receivedAt.UTC().Truncate(24 * time.Hour)
	}

	var txnID string
	err = tx.QueryRow(context.Background(), `
		insert into transactions (venmo_txn_id, txn_type, amount, counterparty, venmo_handle, note, txn_date, gmail_message_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8)
		on conflict (venmo_txn_id) where venmo_txn_id is not null
		do update set gmail_message_id = transactions.gmail_message_id
		returning id
	`,
		sOrNil(r.VenmoTxnID),
		string(r.TxnType),
		r.Amount,
		r.Counterparty,
		sOrNil(r.VenmoHandle),
		sOrNil(venmo.CleanNote(r.Note)),
		txnDate,
		gmailMsgID,
	).Scan(&txnID)
	if err != nil {
		return fmt.Errorf("insert transaction: %w", err)
	}

	_, err = tx.Exec(context.Background(), `
		insert into raw_emails (gmail_message_id, transaction_id, subject, sender, body, skipped, received_at)
		values ($1, $2, $3, $4, $5, false, $6)
		on conflict (gmail_message_id) do nothing
	`, gmailMsgID, txnID, subject, from, body, receivedAt)
	if err != nil {
		return fmt.Errorf("insert raw_email: %w", err)
	}

	return tx.Commit(context.Background())
}

// Stop shuts down the polling goroutine.
func (s *Service) Stop() {
	close(s.stopCh)
}

// -- helpers --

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
		b, err := base64.URLEncoding.DecodeString(part.Body.Data)
		if err != nil {
			b, _ = base64.StdEncoding.DecodeString(part.Body.Data)
		}
		return string(b)
	}
	for _, child := range part.Parts {
		if s := extractHTMLBody(child); s != "" {
			return s
		}
	}
	return ""
}

func parseDateHeader(s string) time.Time {
	formats := []string{
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 +0000",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Now()
}

func sOrNil(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}
