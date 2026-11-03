package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"github.com/jackc/pgx/v5"
	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

func main() {
	tb, _ := os.ReadFile("token.json")
	var tok oauth2.Token
	if err := json.Unmarshal(tb, &tok); err != nil {
		panic(err)
	}
	cb, _ := os.ReadFile("credentials.json")
	conf, err := google.ConfigFromJSON(cb, "https://mail.google.com/ https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/gmail.modify")
	if err != nil {
		conf, err = google.ConfigFromJSON(cb)
		if err != nil { panic(err) }
	}
	ts := conf.TokenSource(context.Background(), &tok)
	srv, err := gmail.NewService(context.Background(), option.WithTokenSource(ts))
	if err != nil {
		panic(err)
	}
	me := os.Getenv("GMAIL_USER_EMAIL")
	if me == "" {
		panic("GMAIL_USER_EMAIL not set")
	}
	since := time.Now().AddDate(0, 0, -45)
	q := fmt.Sprintf("from:venmo@venmo.com after:%d", since.Unix())
	resp, err := srv.Users.Messages.List(me).Q(q).MaxResults(100).Do()
	if err != nil {
		panic(err)
	}
	fmt.Println("gmail venmo emails (45d):", len(resp.Messages))
	dsn := os.Getenv("DATABASE_URL")
	pc, err := pgx.Connect(context.Background(), dsn)
	if err != nil { panic(err) }
	for _, m := range resp.Messages {
		var subj string
		err := pc.QueryRow(context.Background(),
			`select coalesce(subject,'(NOT IN DB)') from raw_emails where gmail_message_id=$1`, m.Id).Scan(&subj)
		if err != nil { subj = "(NOT IN DB)" }
		fmt.Println(m.Id, "|", subj)
	}
}
