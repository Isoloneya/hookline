package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"hookline/internal/delivery"
)

func main() {
	secret := os.Getenv("SIGNING_SECRET")
	addr := os.Getenv("RECEIVER_ADDR")
	if addr == "" {
		addr = ":9000"
	}
	failFirst, _ := strconv.Atoi(os.Getenv("FAIL_FIRST"))
	var seen atomic.Int64

	http.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		n := seen.Add(1)

		verdict := "no secret configured"
		if secret != "" {
			if err := delivery.Verify(secret, r.Header.Get("X-Hookline-Signature"), body, time.Now(), 5*time.Minute); err != nil {
				verdict = "REJECTED: " + err.Error()
			} else {
				verdict = "signature ok"
			}
		}
		fmt.Printf("#%d delivery=%s attempt=%s event=%s type=%s %s body=%s\n",
			n,
			r.Header.Get("X-Hookline-Delivery-Id"),
			r.Header.Get("X-Hookline-Attempt"),
			r.Header.Get("X-Hookline-Event-Id"),
			r.Header.Get("X-Hookline-Event-Type"),
			verdict,
			body,
		)

		if int(n) <= failFirst {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	log.Fatal(http.ListenAndServe(addr, nil))
}
