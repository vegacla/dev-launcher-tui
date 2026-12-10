package health

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"syscall"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

var client = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func Check(ctx context.Context, h config.Health) error {
	ctx, cancel := context.WithTimeout(ctx, h.Timeout)
	defer cancel()
	switch h.Type {
	case "tcp":
		var dial net.Dialer
		conn, err := dial.DialContext(ctx, "tcp", net.JoinHostPort(h.Host, strconv.Itoa(h.Port)))
		if err != nil {
			return err
		}
		return conn.Close()
	case "http":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(req)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		status := response.StatusCode
		if (h.Status > 0 && status != h.Status) || (h.Status == 0 && (status < 200 || status >= 300)) {
			return fmt.Errorf("health endpoint returned HTTP %d", status)
		}
	}
	return nil
}

func CheckPorts(ports []int) error {
	for _, port := range ports {
		for _, network := range []string{"tcp4", "tcp6"} {
			host := "0.0.0.0"
			if network == "tcp6" {
				host = "::"
			}
			listener, err := net.Listen(network, net.JoinHostPort(host, strconv.Itoa(port)))
			if err != nil {
				if network == "tcp6" && (errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT) || errors.Is(err, syscall.EADDRNOTAVAIL)) {
					continue
				}
				return fmt.Errorf("TCP port %d unavailable (%s): %w", port, network, err)
			}
			_ = listener.Close()
		}
	}
	return nil
}
