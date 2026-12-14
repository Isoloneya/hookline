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

func isBlocked(ip net.IP) bool { return IsBlockedIP(ip) }

// blockedRanges — адреси, куди вебхуки не повинні потрапляти навіть за публічного DNS-імені:
// діапазони, які не є публічним інтернетом або дають доступ до внутрішніх мереж.
var blockedRanges = parseCIDRs(
	"0.0.0.0/8",       // "ця мережа"
	"100.64.0.0/10",   // CGNAT, також адреси метаданих деяких хмар
	"192.0.0.0/24",    // IETF-призначення
	"192.0.2.0/24",    // TEST-NET-1
	"198.18.0.0/15",   // тестування продуктивності
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"240.0.0.0/4",     // зарезервовано, включно з broadcast
	"64:ff9b::/96",    // NAT64: вбудовує IPv4, можливий доступ до приватних адрес
	"64:ff9b:1::/48",  // локальний NAT64
	"2001:db8::/32",   // документація
	"2002::/16",       // 6to4: вбудовує IPv4
	"100::/64",        // discard-only
)

func parseCIDRs(values ...string) []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(values))
	for _, value := range values {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			panic(err)
		}
		nets = append(nets, network)
	}
	return nets
}

// IsBlockedIP повідомляє, чи заборонено надсилати вебхуки на цю адресу.
func IsBlockedIP(ip net.IP) bool {
	if ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() {
		return true
	}
	for _, network := range blockedRanges {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func truncate(text string) string {
	if len(text) > maxErrorLength {
		return text[:maxErrorLength]
	}
	return text
}
