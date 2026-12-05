package adapters

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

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

// AcquireEvent executes SET <key> 1 NX EX <ttl_seconds> in Valkey for webhook deduplication.
// Returns true if the key was newly created, false if it already existed.
func (v *ValkeyClient) AcquireEvent(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if v == nil || v.client == nil {
		return false, fmt.Errorf("valkey client is not initialized")
	}
	secs := int64(ttl.Seconds())
	if secs <= 0 {
		secs = 300
	}
	cmd := v.client.B().Set().Key(key).Value("1").Nx().ExSeconds(secs).Build()
	err := v.client.Do(ctx, cmd).Error()
	if err == nil {
		return true, nil
	}
	if valkey.IsValkeyNil(err) {
		return false, nil
	}
	return false, fmt.Errorf("valkey set nx: %w", err)
}

// Publish sends a payload to a Valkey Pub/Sub channel.
func (v *ValkeyClient) Publish(ctx context.Context, channel string, payload []byte) error {
	if v == nil || v.client == nil {
		return fmt.Errorf("valkey client is not initialized")
	}
	cmd := v.client.B().Publish().Channel(channel).Message(string(payload)).Build()
	if err := v.client.Do(ctx, cmd).Error(); err != nil {
		return fmt.Errorf("valkey publish: %w", err)
	}
	return nil
}

// Subscribe listens on a Valkey Pub/Sub channel using a dedicated connection and PubSubHooks.
// It waits until SUBSCRIBE is acknowledged (or ctx is canceled) before returning.
func (v *ValkeyClient) Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error) {
	if v == nil || v.client == nil {
		return nil, nil, fmt.Errorf("valkey client is not initialized")
	}

	c, cancel := v.client.Dedicate()
	messages := make(chan []byte, 64)
	subscribed := make(chan struct{})
	done := make(chan struct{})

	var subOnce sync.Once
	wait := c.SetPubSubHooks(valkey.PubSubHooks{
		OnSubscription: func(s valkey.PubSubSubscription) {
			if s.Kind == "subscribe" && s.Channel == channel {
				subOnce.Do(func() { close(subscribed) })
			}
		},
		OnMessage: func(m valkey.PubSubMessage) {
			if m.Channel != channel {
				return
			}
			msg := []byte(m.Message)
			select {
			case messages <- msg:
			case <-done:
			default:
				// Slow consumer: drop event rather than blocking the Valkey reader loop.
			}
		},
	})

	if err := c.Do(ctx, c.B().Subscribe().Channel(channel).Build()).Error(); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("valkey subscribe: %w", err)
	}

	select {
	case <-subscribed:
	case <-ctx.Done():
		cancel()
		return nil, nil, ctx.Err()
	case err := <-wait:
		cancel()
		if err != nil {
			return nil, nil, fmt.Errorf("valkey subscribe wait: %w", err)
		}
		return nil, nil, fmt.Errorf("valkey subscription closed unexpectedly")
	}

	var closeOnce sync.Once
	unsub := func() {
		closeOnce.Do(func() {
			close(done)
			unsubCtx, unsubCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = c.Do(unsubCtx, c.B().Unsubscribe().Channel(channel).Build()).Error()
			unsubCancel()
			cancel()
		})
	}

	go func() {
		select {
		case <-wait:
		case <-ctx.Done():
			unsub()
			<-wait
		}
		close(messages)
	}()

	return messages, unsub, nil
}

// Close releases underlying Valkey connections.
func (v *ValkeyClient) Close() {
	if v != nil && v.client != nil {
		v.client.Close()
	}
}
