package delivery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrBadSignature   = errors.New("invalid signature")
	ErrStaleSignature = errors.New("signature timestamp is outside the tolerance window")
)

func Sign(secret string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", at.Unix())
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", at.Unix(), hex.EncodeToString(mac.Sum(nil)))
}

func Verify(secret, header string, body []byte, now time.Time, tolerance time.Duration) error {
	var stamp, signature string
	for _, part := range strings.Split(header, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		switch key {
		case "t":
			stamp = value
		case "v1":
			signature = value
		}
	}
	unix, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || signature == "" {
		return ErrBadSignature
	}
	signedAt := time.Unix(unix, 0)
	expected := Sign(secret, signedAt, body)
	if !hmac.Equal([]byte(expected), []byte("t="+stamp+",v1="+signature)) {
		return ErrBadSignature
	}
	if diff := now.Sub(signedAt); diff > tolerance || diff < -tolerance {
		return ErrStaleSignature
	}
	return nil
}
