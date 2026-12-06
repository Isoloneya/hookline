package delivery

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"
)

const (
	maxResponseBytes = 2048
	maxErrorLength   = 500
)

var ErrBlockedTarget = errors.New("target address is not allowed")

type HTTPSender struct {
	client *http.Client
	now    func() time.Time
}

func NewHTTPSender(timeout time.Duration, allowPrivate bool) *HTTPSender {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.Control = guardTarget
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          100,
		IdleConnTimeout:       30 * time.Second,
	}
	return &HTTPSender{
		client: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}
}

func (s *HTTPSender) Send(ctx context.Context, job Job) Outcome {
	started := s.now()
	finish := func(outcome Outcome) Outcome {
		outcome.Duration = s.now().Sub(started)
		return outcome
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, job.URL, bytes.NewReader(job.Payload))
	if err != nil {
		return finish(Outcome{Err: truncate(err.Error())})
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Hookline/1.0")
	request.Header.Set("X-Hookline-Event-Id", strconv.FormatInt(job.EventID, 10))
	request.Header.Set("X-Hookline-Event-Type", job.EventType)
	request.Header.Set("X-Hookline-Delivery-Id", strconv.FormatInt(job.DeliveryID, 10))
	request.Header.Set("X-Hookline-Attempt", strconv.Itoa(job.Attempts+1))
	request.Header.Set("X-Hookline-Signature", Sign(job.Secret, started, job.Payload))

	response, err := s.client.Do(request)
	if err != nil {
		return finish(Outcome{Err: truncate(err.Error())})
	}
	defer response.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	return finish(Outcome{StatusCode: response.StatusCode, Body: string(body)})
}

func guardTarget(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || isBlocked(ip) {
		return ErrBlockedTarget
	}
	return nil
}

func isBlocked(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast()
}

func truncate(text string) string {
	if len(text) > maxErrorLength {
		return text[:maxErrorLength]
	}
	return text
}
