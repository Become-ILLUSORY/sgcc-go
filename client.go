package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Client talks to the native app gateway (csc-service) only.
type Client struct {
	http *http.Client
	cfg  *configStore
}

func newClient(cfg *configStore) *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}, cfg: cfg}
}

func (c *Client) assocID() string {
	return c.cfg.assocID(func() string { return randomKey(32) })
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	default:
		return 0
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
