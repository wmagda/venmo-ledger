package main

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

func main() {
	conn, err := pgx.Connect(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	defer conn.Close(context.Background())
	id := os.Args[1]
	ct, err := conn.Exec(context.Background(), `delete from raw_emails where gmail_message_id=$1 and skipped=true`, id)
	if err != nil {
		panic(err)
	}
	fmt.Println("deleted rows:", ct.RowsAffected())
}
