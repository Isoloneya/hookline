package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hookline/internal/auth"
)

func main() {
	name := flag.String("name", "local", "api key name")
	target := flag.String("target", "", "webhook receiver URL; creates an endpoint when set")
	types := flag.String("types", "order.paid", "comma-separated event types for the endpoint")
	fixedSecret := flag.String("secret", "", "signing secret for the endpoint; generated when empty")
	flag.Parse()

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		fail("DATABASE_URL is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fail(err.Error())
	}
	defer conn.Close(ctx)

	key, prefix, hash, err := auth.NewAPIKey()
	if err != nil {
		fail(err.Error())
	}
	if _, err := conn.Exec(ctx, `INSERT INTO api_keys (name, key_hash, prefix) VALUES ($1, $2, $3)`, *name, hash, prefix); err != nil {
		fail(err.Error())
	}
	fmt.Println("api key:", key)

	if *target == "" {
		return
	}

	secret := *fixedSecret
	if secret == "" {
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			fail(err.Error())
		}
		secret = "whsec_" + hex.EncodeToString(raw)
	}
	eventTypes := strings.Split(*types, ",")
	if _, err := conn.Exec(ctx, `INSERT INTO endpoints (url, secret, event_types) VALUES ($1, $2, $3)`, *target, secret, eventTypes); err != nil {
		fail(err.Error())
	}
	fmt.Println("endpoint:", *target)
	fmt.Println("signing secret:", secret)
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
