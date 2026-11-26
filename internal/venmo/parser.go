// Package venmo parses Venmo payment notification emails into structured transactions.
package venmo

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wmagda/venmo-ledger/internal/models"
)

// Parser extracts data from Venmo email HTML bodies.
type Parser struct{}

// New creates a new Venmo email parser.
func New() *Parser {
	return &Parser{}
}

// ClassifyResult holds the parsed Venmo email data.
type ClassifyResult struct {
	TxnType      models.TransactionType
	Counterparty string
	Amount       float64
	Note         string
	VenmoHandle  string
	TxnDate      time.Time
	VenmoTxnID   string
}

// Known email type classifications.
const (
	typePaymentReceived = iota
	typePaymentSent
	typeStatement
	typeOther
)

// Classify parses a Venmo email from its subject and HTML body.
// Returns the extracted transaction data. If IsVenmoEmail is false, the email
// is not a Venmo payment notification (e.g., a monthly statement).
func (p *Parser) Classify(subject, from, body string) (*ClassifyResult, bool) {
	if !strings.Contains(strings.ToLower(from), "venmo@venmo.com") {
		return nil, false
	}

	emailType := classifyEmailType(subject)
	switch emailType {
	case typeStatement, typeOther:
		return nil, false
	case typePaymentReceived:
		return p.parsePaymentReceived(subject, body)
	case typePaymentSent:
		return p.parsePaymentSent(subject, body)
	}
	return nil, false
}

func classifyEmailType(subject string) int {
	subj := strings.TrimSpace(subject)
	switch {
	case strings.Contains(subj, "statement is ready"):
		return typeStatement
	case strings.Contains(subj, "paid you"):
		return typePaymentReceived
	case rePaidToAccount.MatchString(subj): // "Alex Taylor paid $10.00 to your Venmo account."
		return typePaymentReceived
	case strings.Contains(subj, "You paid"):
		return typePaymentSent
	default:
		return typeOther
	}
}

// subject patterns
var (
	rePaidReceived = regexp.MustCompile(`^(.+?)\s+paid you\s+\$?(\d+\.?\d*)`)
	rePaidToAccount = regexp.MustCompile(`^(.+?)\s+paid\s+\$?(\d+\.?\d*)\s+to your Venmo account`)
	rePaidSent     = regexp.MustCompile(`^You paid\s+(.+?)\s+\$?(\d+\.?\d*)`)
)

// HTML extraction patterns
var (
	reAmountText    = regexp.MustCompile(`amount-container__amount-text[^>]*>([\d,]+)`)
	reCentsText     = regexp.MustCompile(`amount-container__text-high[^>]*>\s*(\d{2})\s*<`)
	reProfileAlt    = regexp.MustCompile(`alt="([^"]+?)\s+image"`)
	reNote          = regexp.MustCompile(`transaction-note[^>]*>([^<]+)`)
	reTransactionID = regexp.MustCompile(`Transaction ID</h3>\s*<p[^>]*>\s*(\d+)`)
	reDateField     = regexp.MustCompile(`Date</h3>\s*<p[^>]*>\s*([^<]+)`)
	reSentTo        = regexp.MustCompile(`Sent to</h3>\s*<p[^>]*>\s*([^<]+)`)
	reReceivedFrom  = regexp.MustCompile(`Received from</h3>\s*<p[^>]*>\s*([^<]+)`)
)

func (p *Parser) parsePaymentReceived(subject, body string) (*ClassifyResult, bool) {
	r := &ClassifyResult{TxnType: models.TxnPaymentReceived}

	// From subject: "Alice Rivera paid you $10.00"
	if matches := rePaidReceived.FindStringSubmatch(subject); len(matches) >= 3 {
		r.Counterparty = strings.TrimSpace(matches[1])
		r.Amount = parseAmount(matches[2])
	} else if matches := rePaidToAccount.FindStringSubmatch(subject); len(matches) >= 3 {
		r.Counterparty = strings.TrimSpace(matches[1])
		r.Amount = parseAmount(matches[2])
	}

	// HTML extraction
	if body != "" {
		if m := reProfileAlt.FindStringSubmatch(body); len(m) >= 2 {
			r.Counterparty = strings.TrimSpace(m[1])
		}

		if m := reAmountText.FindStringSubmatch(body); len(m) >= 2 {
			amt := strings.TrimSpace(m[1])
			if m2 := reCentsText.FindStringSubmatch(body); len(m2) >= 2 {
				amt = amt + "." + m2[1]
			}
			r.Amount = parseAmount(amt)
		}

		if m := reNote.FindStringSubmatch(body); len(m) >= 2 {
			r.Note = strings.TrimSpace(m[1])
		}

		if m := reTransactionID.FindStringSubmatch(body); len(m) >= 2 {
			r.VenmoTxnID = strings.TrimSpace(m[1])
		}

		// "Received from" = the payer's handle. Do NOT use "Sent to" here:
		// in received-payment emails (especially "paid $X to your Venmo
		// account"), "Sent to" is the destination account (ours), not the
		// counterparty.
		if m := reReceivedFrom.FindStringSubmatch(body); len(m) >= 2 {
			r.VenmoHandle = strings.TrimSpace(m[1])
		}

		if m := reDateField.FindStringSubmatch(body); len(m) >= 2 {
			r.TxnDate = parseVenmoDate(strings.TrimSpace(m[1]))
		}
	}

	if r.Amount <= 0 || r.Counterparty == "" {
		return nil, false
	}
	return r, true
}

func (p *Parser) parsePaymentSent(subject, body string) (*ClassifyResult, bool) {
	r := &ClassifyResult{TxnType: models.TxnPaymentSent}

	if matches := rePaidSent.FindStringSubmatch(subject); len(matches) >= 3 {
		r.Counterparty = strings.TrimSpace(matches[1])
		r.Amount = parseAmount(matches[2])
	}

	// Same HTML structure, just labeled differently
	if body != "" {
		if m := reProfileAlt.FindStringSubmatch(body); len(m) >= 2 {
			r.Counterparty = strings.TrimSpace(m[1])
		}
		if m := reAmountText.FindStringSubmatch(body); len(m) >= 2 {
			amt := strings.TrimSpace(m[1])
			if m2 := reCentsText.FindStringSubmatch(body); len(m2) >= 2 {
				amt = amt + "." + m2[1]
			}
			r.Amount = parseAmount(amt)
		}
		if m := reNote.FindStringSubmatch(body); len(m) >= 2 {
			r.Note = strings.TrimSpace(m[1])
		}
		if m := reTransactionID.FindStringSubmatch(body); len(m) >= 2 {
			r.VenmoTxnID = strings.TrimSpace(m[1])
		}
		// "Sent to" = the recipient's handle (the counterparty when we pay).
		if m := reSentTo.FindStringSubmatch(body); len(m) >= 2 {
			r.VenmoHandle = strings.TrimSpace(m[1])
		}
		if m := reDateField.FindStringSubmatch(body); len(m) >= 2 {
			r.TxnDate = parseVenmoDate(strings.TrimSpace(m[1]))
		}
	}

	if r.Amount <= 0 || r.Counterparty == "" {
		return nil, false
	}
	return r, true
}

func parseAmount(s string) float64 {
	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimPrefix(s, "$")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	// Round to 2 decimal places
	return math.Round(f*100) / 100
}

// Venmo date formats: "Jun 22, 2026", "Jun 01, 2026"
var venmoDateFormats = []string{
	"Jan 02, 2006",
	"January 02, 2006",
	"Jan 2, 2006",
}

func parseVenmoDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, f := range venmoDateFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// IsVenmoPaymentEmail returns true if the email is from Venmo and is a payment notification
// (not a statement or other email).
func IsVenmoPaymentEmail(subject, from string) bool {
	if !strings.Contains(strings.ToLower(from), "venmo@venmo.com") {
		return false
	}
	t := classifyEmailType(subject)
	return t == typePaymentReceived || t == typePaymentSent
}

// CleanNote removes common emoji/whitespace artifacts from Venmo notes.
func CleanNote(note string) string {
	// Remove emoji variants of the money bag/send icon
	note = strings.ReplaceAll(note, "💸", "")
	note = strings.TrimSpace(note)
	// Collapse multiple spaces
	re := regexp.MustCompile(`\s+`)
	note = re.ReplaceAllString(note, " ")
	return note
}

// FormatAmount returns the amount as a string like "$10.00".
func FormatAmount(amount float64) string {
	return fmt.Sprintf("$%.2f", amount)
}
