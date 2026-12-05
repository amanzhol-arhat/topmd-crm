package adapters

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/valkey-io/valkey-go"
)

// ValkeyClient wraps valkey-go for health checks, caching, and webhook deduplication.
type ValkeyClient struct {
	client valkey.Client
}

// NewValkeyClient initializes a Valkey client from a URL (e.g. redis://localhost:6379/0)
// or bare host:port string.
func NewValkeyClient(rawURL string) (*ValkeyClient, error) {
	opts, err := parseValkeyURL(rawURL)
	if err != nil {
		return nil, err
	}
	client, err := valkey.NewClient(opts)
	if err != nil {
		return nil, fmt.Errorf("create valkey client: %w", err)
	}
	return &ValkeyClient{client: client}, nil
}

func parseValkeyURL(rawURL string) (valkey.ClientOption, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return valkey.ClientOption{}, fmt.Errorf("VALKEY_URL is empty")
	}
	if !strings.Contains(trimmed, "://") {
		return valkey.ClientOption{InitAddress: []string{trimmed}}, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return valkey.ClientOption{}, fmt.Errorf("parse VALKEY_URL: %w", err)
	}
	host := u.Host
	if host == "" {
		return valkey.ClientOption{}, fmt.Errorf("VALKEY_URL missing host")
	}
	if !strings.Contains(host, ":") {
		host += ":6379"
	}

	opts := valkey.ClientOption{
		InitAddress: []string{host},
	}
	if u.User != nil {
		opts.Username = u.User.Username()
		if pw, ok := u.User.Password(); ok {
			opts.Password = pw
		}
	}
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		db, err := strconv.Atoi(p)
		if err != nil {
			return valkey.ClientOption{}, fmt.Errorf("invalid valkey db index %q: %w", p, err)
		}
		opts.SelectDB = db
	}
	return opts, nil
}

// Ping verifies connectivity to Valkey.
func (v *ValkeyClient) Ping(ctx context.Context) error {
	if v == nil || v.client == nil {
		return fmt.Errorf("valkey client is not initialized")
	}
	return v.client.Do(ctx, v.client.B().Ping().Build()).Error()
}

// Close releases underlying Valkey connections.
func (v *ValkeyClient) Close() {
	if v != nil && v.client != nil {
		v.client.Close()
	}
}
