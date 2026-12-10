package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"hookline/internal/password"
	"hookline/internal/store"
	"hookline/internal/user"
)

func main() {
	email := flag.String("email", "", "administrator email")
	flag.Parse()

	url := os.Getenv("DATABASE_URL")
	pass := os.Getenv("ADMIN_PASSWORD")
	if url == "" || pass == "" || *email == "" {
		fail("DATABASE_URL, ADMIN_PASSWORD and -email are required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := store.Open(ctx, url)
	if err != nil {
		fail(err.Error())
	}
	defer db.Close()

	service, err := user.NewService(db, password.Bcrypt{})
	if err != nil {
		fail(err.Error())
	}
	created, err := service.Create(ctx, 0, *email, pass, user.RoleAdmin)
	if errors.Is(err, user.ErrEmailTaken) {
		fail("a user with this email already exists")
	}
	if err != nil {
		fail(err.Error())
	}
	fmt.Println("administrator created:", created.Email)
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
