// Package pushnotify delivers Web Push notifications for sandbox state transitions
// using the shared internal/webpush client.
package pushnotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/webpush"
)

// Notification is the JSON payload delivered to the browser Service Worker.
type Notification struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	URL     string `json:"url"`
	Sandbox string `json:"sandbox,omitempty"`
	State   string `json:"state,omitempty"`
	Tag     string `json:"tag,omitempty"`
}

// Sender abstracts webpush.Client.Send for testing.
type Sender interface {
	Send(ctx context.Context, sub webpush.Subscription, payload []byte, opts webpush.Options) error
}

// Options configures the push notification service.
type Options struct {
	DataDir         string
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	VAPIDSubject    string
	HTTPClient      *http.Client
	Sender          Sender
	Logger          *slog.Logger
}

// Service manages VAPID keys, per-owner push subscriptions, and notification delivery.
type Service struct {
	dataDir string
	keys    webpush.VAPIDKeys
	sender  Sender
	logger  *slog.Logger

	mu   sync.RWMutex
	subs map[string][]webpush.Subscription // normalized owner -> subscriptions
}

// New initializes a Service, loading or generating VAPID keys and loading persisted subscriptions.
func New(opts Options) (*Service, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	subject := strings.TrimSpace(opts.VAPIDSubject)
	if subject == "" {
		subject = "mailto:sandbox-control@example.com"
	}

	keys, err := resolveVAPIDKeys(opts.DataDir, opts.VAPIDPublicKey, opts.VAPIDPrivateKey)
	if err != nil {
		return nil, err
	}

	sender := opts.Sender
	if sender == nil {
		sender = webpush.NewClient(webpush.ClientOptions{
			HTTPClient: opts.HTTPClient,
			VAPIDKeys:  keys,
			Subject:    subject,
		})
	}

	s := &Service{
		dataDir: opts.DataDir,
		keys:    keys,
		sender:  sender,
		logger:  opts.Logger,
		subs:    map[string][]webpush.Subscription{},
	}
	if err := s.loadSubscriptions(); err != nil {
		return nil, err
	}
	return s, nil
}

// PublicKey returns the base64url-encoded VAPID application server public key.
func (s *Service) PublicKey() string {
	return s.keys.PublicKey
}

// Subscribe stores or updates a Web Push subscription for userOwner.
func (s *Service) Subscribe(userOwner string, sub webpush.Subscription) error {
	key := owner.LabelValue(userOwner)
	if key == "" {
		return errors.New("pushnotify: owner is required")
	}
	sub.Endpoint = strings.TrimSpace(sub.Endpoint)
	sub.Keys.P256dh = strings.TrimSpace(sub.Keys.P256dh)
	sub.Keys.Auth = strings.TrimSpace(sub.Keys.Auth)
	if sub.Endpoint == "" || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return errors.New("pushnotify: endpoint, p256dh, and auth are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.subs[key]
	replaced := false
	for i := range list {
		if list[i].Endpoint == sub.Endpoint {
			list[i] = sub
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, sub)
	}
	s.subs[key] = list
	return s.saveSubscriptionsLocked()
}

// Unsubscribe removes a subscription endpoint for userOwner.
func (s *Service) Unsubscribe(userOwner, endpoint string) error {
	key := owner.LabelValue(userOwner)
	endpoint = strings.TrimSpace(endpoint)
	if key == "" || endpoint == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.subs[key]
	filtered := list[:0]
	for _, sub := range list {
		if sub.Endpoint != endpoint {
			filtered = append(filtered, sub)
		}
	}
	if len(filtered) == 0 {
		delete(s.subs, key)
	} else {
		s.subs[key] = filtered
	}
	return s.saveSubscriptionsLocked()
}

// Notify delivers msg to all active subscriptions registered by userOwner.
// Expired subscriptions (HTTP 404/410) are automatically pruned.
func (s *Service) Notify(ctx context.Context, userOwner string, msg Notification) error {
	key := owner.LabelValue(userOwner)
	if key == "" {
		return nil
	}
	s.mu.RLock()
	targets := append([]webpush.Subscription(nil), s.subs[key]...)
	s.mu.RUnlock()
	if len(targets) == 0 {
		return nil
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	opts := webpush.Options{
		TTL:     3600,
		Urgency: webpush.UrgencyHigh,
		Topic:   msg.Tag,
	}

	var expired []string
	var firstErr error
	for _, sub := range targets {
		if sendErr := s.sender.Send(ctx, sub, payload, opts); sendErr != nil {
			if webpush.IsSubscriptionExpired(sendErr) {
				expired = append(expired, sub.Endpoint)
				continue
			}
			s.logger.Warn("web push delivery failed", "owner", key, "error", sendErr)
			if firstErr == nil {
				firstErr = sendErr
			}
		}
	}
	for _, ep := range expired {
		_ = s.Unsubscribe(key, ep)
	}
	return firstErr
}

// NotifyAll delivers msg to every subscribed user (used for system-wide automation runs).
func (s *Service) NotifyAll(ctx context.Context, msg Notification) error {
	s.mu.RLock()
	owners := make([]string, 0, len(s.subs))
	for k := range s.subs {
		owners = append(owners, k)
	}
	s.mu.RUnlock()
	var firstErr error
	for _, o := range owners {
		if err := s.Notify(ctx, o, msg); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func resolveVAPIDKeys(dataDir, pub, priv string) (webpush.VAPIDKeys, error) {
	pub = strings.TrimSpace(pub)
	priv = strings.TrimSpace(priv)
	if pub != "" || priv != "" {
		keys := webpush.VAPIDKeys{PublicKey: pub, PrivateKey: priv}
		if err := webpush.ValidateVAPIDKeys(keys); err != nil {
			return webpush.VAPIDKeys{}, fmt.Errorf("invalid configured VAPID keys: %w", err)
		}
		return keys, nil
	}

	if dataDir != "" {
		path := filepath.Join(dataDir, "vapid.json")
		if raw, err := os.ReadFile(path); err == nil {
			var keys webpush.VAPIDKeys
			if jsonErr := json.Unmarshal(raw, &keys); jsonErr == nil && webpush.ValidateVAPIDKeys(keys) == nil {
				return keys, nil
			}
		}
		generated, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return webpush.VAPIDKeys{}, err
		}
		if err := writeAtomicJSON(path, generated); err != nil {
			return webpush.VAPIDKeys{}, fmt.Errorf("persist generated VAPID keys: %w", err)
		}
		return *generated, nil
	}

	generated, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return webpush.VAPIDKeys{}, err
	}
	return *generated, nil
}

func (s *Service) loadSubscriptions() error {
	if s.dataDir == "" {
		return nil
	}
	path := filepath.Join(s.dataDir, "subscriptions.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read push subscriptions: %w", err)
	}
	var loaded map[string][]webpush.Subscription
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return fmt.Errorf("decode push subscriptions: %w", err)
	}
	if loaded != nil {
		s.subs = loaded
	}
	return nil
}

func (s *Service) saveSubscriptionsLocked() error {
	if s.dataDir == "" {
		return nil
	}
	return writeAtomicJSON(filepath.Join(s.dataDir, "subscriptions.json"), s.subs)
}

func writeAtomicJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
