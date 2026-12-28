package razorpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const BaseURL = "https://api.razorpay.com/v1"

// Client wraps Razorpay Orders, Subscriptions, and Webhook/Payment signature verification.
type Client struct {
	Mode          string
	KeyID         string
	KeySecret     string
	WebhookSecret string
	HTTPClient    *http.Client
}

// NewClient initializes a Razorpay client (test or live mode).
func NewClient(mode, keyID, keySecret, webhookSecret string) *Client {
	if mode == "" {
		mode = "test"
	}
	return &Client{
		Mode:          mode,
		KeyID:         strings.TrimSpace(keyID),
		KeySecret:     strings.TrimSpace(keySecret),
		WebhookSecret: strings.TrimSpace(webhookSecret),
		HTTPClient:    &http.Client{Timeout: 30 * time.Second},
	}
}

// IsConfigured reports whether real Razorpay API keys are configured.
func (c *Client) IsConfigured() bool {
	return c.KeyID != "" && !strings.Contains(c.KeyID, "placeholder") &&
		c.KeySecret != "" && !strings.HasPrefix(c.KeySecret, "replace_")
}

// OrderResponse represents a Razorpay order in integer paise.
type OrderResponse struct {
	ID          string `json:"id"`
	AmountPaise int64  `json:"amount"`
	Currency    string `json:"currency"`
	Receipt     string `json:"receipt"`
	Status      string `json:"status"`
	IsSimulated bool   `json:"is_simulated"`
}

// CreateOrder creates a Razorpay order for the given amount in integer paise.
func (c *Client) CreateOrder(ctx context.Context, amountPaise int64, receipt string) (*OrderResponse, error) {
	if !c.IsConfigured() {
		return &OrderResponse{
			ID:          fmt.Sprintf("order_sim_%d", time.Now().UnixNano()),
			AmountPaise: amountPaise,
			Currency:    "INR",
			Receipt:     receipt,
			Status:      "created",
			IsSimulated: true,
		}, nil
	}

	payload, _ := json.Marshal(map[string]interface{}{
		"amount":   amountPaise,
		"currency": "INR",
		"receipt":  receipt,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL+"/orders", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.KeyID, c.KeySecret)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("razorpay create order failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var out OrderResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// VerifyPaymentSignature validates Razorpay checkout signature: HMAC_SHA256(order_id + "|" + payment_id, key_secret).
func VerifyPaymentSignature(orderID, paymentID, signatureHex, keySecret string) bool {
	mac := hmac.New(sha256.New, []byte(keySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(signatureHex)), []byte(expected))
}

// VerifyWebhookSignature validates X-Razorpay-Signature against raw request body.
func VerifyWebhookSignature(rawBody []byte, signatureHex, webhookSecret string) bool {
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(signatureHex)), []byte(expected))
}
