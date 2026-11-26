package venmo

import (
	"testing"
	"time"

	"github.com/wmagda/venmo-ledger/internal/models"
)

func TestClassify_PaymentReceived(t *testing.T) {
	body := `<html>
		<p class="profile-image"><img alt="Alice Rivera image" src="..."></p>
		<p class="text-center secondary-text title">Alice Rivera paid you</p>
		<div class="amount-container__amount-text">10</div>
		<div class="amount-container__text-high">00</div>
		<p class="transaction-note secondary-text">Class</p>
		<h3>Date</h3><p>Jun 22, 2026</p>
		<h3>Transaction ID</h3><p>4100000000000000001</p>
		<h3>Sent to</h3><p> @youraccount </p>
	</html>`

	p := New()
	result, ok := p.Classify("Alice Rivera paid you $10.00", "Venmo <venmo@venmo.com>", body)
	if !ok {
		t.Fatal("expected classified")
	}
	if result.TxnType != models.TxnPaymentReceived {
		t.Errorf("type: got %s, want payment_received", result.TxnType)
	}
	if result.Counterparty != "Alice Rivera" {
		t.Errorf("counterparty: got %q, want Alice Rivera", result.Counterparty)
	}
	if result.Amount != 10.00 {
		t.Errorf("amount: got %.2f, want 10.00", result.Amount)
	}
	if result.Note != "Class" {
		t.Errorf("note: got %q, want Class", result.Note)
	}
	if result.VenmoTxnID != "4100000000000000001" {
		t.Errorf("txn id: got %s", result.VenmoTxnID)
	}
	if result.VenmoHandle != "" {
		t.Errorf("handle: got %q, want empty (Sent-to is our own account, not the payer's)", result.VenmoHandle)
	}
	if !result.TxnDate.Equal(time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date: got %v, want 2026-06-22", result.TxnDate)
	}
}

func TestClassify_PaymentReceived_ReceivedFromHandle(t *testing.T) {
	// Payer's handle should come from "Received from", never "Sent to".
	body := `<html>
		<p class="profile-image"><img alt="Alice Rivera image" src="..."></p>
		<div class="amount-container__amount-text">10</div>
		<div class="amount-container__text-high">00</div>
		<h3>Date</h3><p>Jun 22, 2026</p>
		<h3>Transaction ID</h3><p>4100000000000000001</p>
		<h3>Sent to</h3><p> @yourorg </p>
		<h3>Received from</h3><p> @alicerivera </p>
	</html>`

	p := New()
	result, ok := p.Classify("Alice Rivera paid you $10.00", "Venmo <venmo@venmo.com>", body)
	if !ok {
		t.Fatal("expected classified")
	}
	if result.VenmoHandle != "@alicerivera" {
		t.Errorf("handle: got %q, want @alicerivera", result.VenmoHandle)
	}
}

func TestClassify_PaymentReceived_HundredDollars(t *testing.T) {
	body := `<html>
		<p class="profile-image"><img alt="Morgan Lee image" src="..."></p>
		<div class="amount-container__amount-text">100</div>
		<div class="amount-container__text-high">00</div>
		<p class="transaction-note secondary-text">June</p>
		<h3>Date</h3><p>Jun 10, 2026</p>
		<h3>Transaction ID</h3><p>4100000000000000002</p>
		<h3>Sent to</h3><p> @youraccount </p>
	</html>`

	p := New()
	result, ok := p.Classify("Morgan Lee paid you $100.00", "Venmo <venmo@venmo.com>", body)
	if !ok {
		t.Fatal("expected classified")
	}
	if result.Amount != 100.00 {
		t.Errorf("amount: got %.2f, want 100.00", result.Amount)
	}
	if result.Counterparty != "Morgan Lee" {
		t.Errorf("counterparty: got %q", result.Counterparty)
	}
	if result.Note != "June" {
		t.Errorf("note: got %q", result.Note)
	}
}

func TestClassify_PaymentSent(t *testing.T) {
	body := `<html>
		<p class="profile-image"><img alt="John Doe image" src="..."></p>
		<div class="amount-container__amount-text">25</div>
		<div class="amount-container__text-high">50</div>
		<h3>Date</h3><p>May 15, 2026</p>
		<h3>Transaction ID</h3><p>4590000000000000000</p>
		<h3>Sent to</h3><p> @johndoe </p>
	</html>`

	p := New()
	result, ok := p.Classify("You paid John Doe $25.50", "Venmo <venmo@venmo.com>", body)
	if !ok {
		t.Fatal("expected classified")
	}
	if result.TxnType != models.TxnPaymentSent {
		t.Errorf("type: got %s, want payment_sent", result.TxnType)
	}
	if result.Counterparty != "John Doe" {
		t.Errorf("counterparty: got %q, want John Doe", result.Counterparty)
	}
	if result.Amount != 25.50 {
		t.Errorf("amount: got %.2f, want 25.50", result.Amount)
	}
}

func TestClassify_Statement_Skipped(t *testing.T) {
	body := "<html>statement content</html>"
	p := New()
	_, ok := p.Classify("@youraccount, your May 2026 statement is ready", "Venmo <venmo@venmo.com>", body)
	if ok {
		t.Fatal("expected statement to be skipped")
	}
}

func TestClassify_NonVenmoEmail_Skipped(t *testing.T) {
	p := New()
	_, ok := p.Classify("Newsletter", "someone@example.com", "")
	if ok {
		t.Fatal("expected non-Venmo email to be skipped")
	}
}

func TestClassify_NoBody_FromSubjectOnly(t *testing.T) {
	p := New()
	result, ok := p.Classify("Jane Smith paid you $50.00", "Venmo <venmo@venmo.com>", "")
	if !ok {
		t.Fatal("expected classified from subject alone")
	}
	if result.Counterparty != "Jane Smith" {
		t.Errorf("counterparty: got %q, want Jane Smith", result.Counterparty)
	}
	if result.Amount != 50.00 {
		t.Errorf("amount: got %.2f, want 50.00", result.Amount)
	}
}

func TestCleanNote(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"Class", "Class"},
		{"June dues", "June dues"},
		{"💸 to Your Org", "to Your Org"},
		{"💸 to Your Org", "to Your Org"},
		{"  Social  ", "Social"},
	}
	for _, tt := range tests {
		got := CleanNote(tt.input)
		if got != tt.want {
			t.Errorf("CleanNote(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestIsVenmoPaymentEmail(t *testing.T) {
	tests := []struct {
		subject string
		from    string
		want    bool
	}{
		{"Alice Rivera paid you $10.00", "Venmo <venmo@venmo.com>", true},
		{"You paid John Doe $25.00", "Venmo <venmo@venmo.com>", true},
		{"Your May 2026 statement is ready", "Venmo <venmo@venmo.com>", false},
		{"Alice Rivera paid you $10.00", "someone@example.com", false},
	}
	for _, tt := range tests {
		got := IsVenmoPaymentEmail(tt.subject, tt.from)
		if got != tt.want {
			t.Errorf("IsVenmoPaymentEmail(%q, %q) = %v, want %v", tt.subject, tt.from, got, tt.want)
		}
	}
}
