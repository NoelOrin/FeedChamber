package handler

import (
	"context"
	"encoding/json"
	"testing"

	"feedchamber/internal/pkg/ssetest"
	"feedchamber/internal/pkg/testnats"
)

// TestSSEGaugeRealtimeStream pins the realtime stream's gauge lifecycle.
func TestSSEGaugeRealtimeStream(t *testing.T) {
	kv := testnats.NewKVStore(t, "handler_sse_realtime")
	h := newRealtimeHandler(kv)
	srv := ssetest.NewSSETestApp(t, "/realtime/stream", h.Stream)

	ssetest.WaitSSEGauge(t, "realtime", 0)
	ssetest.WaitSSEGauge(t, "notification", 0) // other channel must not be touched

	channel := "notif:" + ssetest.SSETestUserID
	stream := ssetest.StartSSEStream(t, srv, "/realtime/stream", `{"channels":["`+channel+`"]}`, func() {
		if err := kv.Publish(context.Background(), channel, []byte(`{"x":1}`)); err != nil {
			t.Logf("publish realtime kick: %v", err)
		}
	})
	ssetest.WaitSSEGauge(t, "realtime", 1)

	var event struct {
		Type    string          `json:"type"`
		Channel string          `json:"channel"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(stream.NextEvent()), &event); err != nil {
		t.Fatalf("first realtime event is not JSON: %v", err)
	}
	if event.Type != "message" {
		t.Fatalf("first realtime event type = %q, want %q", event.Type, "message")
	}
	if event.Channel != channel {
		t.Fatalf("first realtime event channel = %q, want %q", event.Channel, channel)
	}
	if string(event.Payload) != `{"x":1}` {
		t.Fatalf("first realtime event payload = %s, want %s", event.Payload, `{"x":1}`)
	}

	ssetest.WaitSSEGauge(t, "realtime", 1)

	stream.Close()
	ssetest.WaitSSEGauge(t, "realtime", 0)
}
