package realtime

import (
	"encoding/json"
	"sync"
	"time"
)

// Event represents a real-time dashboard update scoped strictly to one tenant.
type Event struct {
	Type      string      `json:"type"`
	TenantID  string      `json:"tenant_id"`
	Payload   interface{} `json:"payload"`
	Timestamp time.Time   `json:"timestamp"`
}

// Hub manages tenant-scoped Server-Sent Events (SSE) subscribers.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan []byte]struct{}
}

// NewHub creates a new real-time event hub.
func NewHub() *Hub {
	return &Hub{
		subscribers: make(map[string]map[chan []byte]struct{}),
	}
}

// Subscribe registers a channel for a specific tenantID.
func (h *Hub) Subscribe(tenantID string) chan []byte {
	ch := make(chan []byte, 32)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subscribers[tenantID] == nil {
		h.subscribers[tenantID] = make(map[chan []byte]struct{})
	}
	h.subscribers[tenantID][ch] = struct{}{}
	return ch
}

// Unsubscribe removes a subscriber channel.
func (h *Hub) Unsubscribe(tenantID string, ch chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.subscribers[tenantID]; ok {
		delete(subs, ch)
		close(ch)
		if len(subs) == 0 {
			delete(h.subscribers, tenantID)
		}
	}
}

// Publish sends an event only to subscribers of the matching tenantID.
func (h *Hub) Publish(tenantID, eventType string, payload interface{}) {
	evt := Event{
		Type:      eventType,
		TenantID:  tenantID,
		Payload:   payload,
		Timestamp: time.Now().UTC(),
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		return
	}

	h.mu.RLock()
	subs := h.subscribers[tenantID]
	h.mu.RUnlock()

	for ch := range subs {
		select {
		case ch <- raw:
		default:
			// Drop if slow consumer so we never block publishers
		}
	}
}
