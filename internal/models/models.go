// Package models defines the domain types for Venmo transactions.
package models

import "time"

// TransactionType indicates the direction of a transaction.
type TransactionType string

const (
	TxnPaymentReceived TransactionType = "payment_received" // someone paid us
	TxnPaymentSent     TransactionType = "payment_sent"     // we paid someone
	TxnBankTransfer    TransactionType = "bank_transfer"    // bank deposit/withdrawal
	TxnExpense         TransactionType = "expense"          // manual expense entry
)

// Transaction represents a single Venmo transaction (or manual expense).
type Transaction struct {
	ID            string          `json:"id"`
	VenmoTxnID    *string         `json:"venmo_txn_id,omitempty"` // Venmo's internal transaction ID
	TxnType       TransactionType `json:"txn_type"`
	Amount        float64         `json:"amount"`       // always positive; direction is in TxnType
	Counterparty  string          `json:"counterparty"` // name of the person or entity
	VenmoHandle   string          `json:"venmo_handle,omitempty"`   // @username
	Note          string          `json:"note,omitempty"`           // Venmo note (e.g. "Class", "June dues")
	Category      string          `json:"category,omitempty"`       // manual category (e.g. "class", "social")
	TxnDate       time.Time       `json:"txn_date"`                 // when the transaction happened (from Venmo)
	GmailMessageID string         `json:"gmail_message_id,omitempty"` // dedup key
	RawEmailBody  string          `json:"-"`                        // raw HTML body (not exposed via API)
	CreatedAt     time.Time       `json:"created_at"`
}

// RawEmail stores the dedup record for a processed Gmail message.
type RawEmail struct {
	ID              string    `json:"id"`
	GmailMessageID  string    `json:"gmail_message_id"`
	TransactionID   *string   `json:"transaction_id,omitempty"`
	Subject         string    `json:"subject"`
	From            string    `json:"from"`
	Body            string    `json:"-"`
	Skipped         bool      `json:"skipped"`
	SkipReason      string    `json:"skip_reason,omitempty"`
	ReceivedAt      time.Time `json:"received_at"`
}
