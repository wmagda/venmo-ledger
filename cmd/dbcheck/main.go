package main

import (
	"context"
	"fmt"
	"time"
	"os"

	"github.com/jackc/pgx/v5"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		panic("DATABASE_URL not set")
	}
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		panic(err)
	}
	defer conn.Close(context.Background())
	rows, err := conn.Query(context.Background(),
		`select re.received_at, re.subject, coalesce(t.counterparty,'-'), coalesce(t.txn_type,'-'), coalesce(t.amount::text,'-'), re.skipped, coalesce(re.skip_reason,'-')
		 from raw_emails re left join transactions t on t.gmail_message_id = re.gmail_message_id
		 where re.subject ilike '%to your venmo account%' order by re.received_at desc`)
	if err != nil {
		panic(err)
	}
	for rows.Next() {
		var t time.Time
		var cp, dir, note, amt, skipReason string
		var skipped bool
		if err := rows.Scan(&t, &note, &cp, &dir, &amt, &skipped, &skipReason); err != nil {
			panic(err)
		}
		fmt.Printf("%s | skipped=%v reason=%s | %s | %s | %s | %s\n", t.Format("2006-01-02"), skipped, skipReason, note, cp, dir, amt)
	}
	// count of last 30 days
	var n int
	conn.QueryRow(context.Background(),
		`SELECT count(*) FROM transactions WHERE txn_date > now() - interval '30 days'`).Scan(&n)
	fmt.Println("last 30 days count:", n)
}
