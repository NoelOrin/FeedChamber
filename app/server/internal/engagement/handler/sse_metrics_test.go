package handler

import (
	"context"
	"encoding/json"
	"testing"

	"feedchamber/internal/engagement/service"
	"feedchamber/internal/mock"
	"feedchamber/internal/pkg/ssetest"
	"feedchamber/internal/pkg/testnats"
)

// TestSSEGaugeNotificationStream pins the notification stream's gauge
// lifecycle: 1 while the client is connected, 0 once it disconnects.
func TestSSEGaugeNotificationStream(t *testing.T) {
	kv := testnats.NewKVStore(t, "handler_sse_notification")
	const unread = int64(7)
	svc := &ssetest.StubNotificationService{Unread: unread}
	h := newNotificationHandler(svc, kv, mock.NewSettingService())
	srv := ssetest.NewSSETestApp(t, "/notifications/stream", h.Stream)

	ssetest.WaitSSEGauge(t, "notification", 0)
	ssetest.WaitSSEGauge(t, "realtime", 0) // other channel must not be touched

	stream := ssetest.StartSSEStream(t, srv, "/notifications/stream", "{}", nil)
	ssetest.WaitSSEGauge(t, "notification", 1)

	var first struct {
		Unread int64 `json:"unread"`
	}
	if err := json.Unmarshal([]byte(stream.NextEvent()), &first); err != nil {
		t.Fatalf("first notification event is not JSON: %v", err)
	}
	if first.Unread != unread {
		t.Fatalf("first notification event unread = %d, want %d", first.Unread, unread)
	}

	ssetest.WaitSSEGauge(t, "notification", 1)

	stream.Close()
	ssetest.WaitSSEGauge(t, "notification", 0)
}

var _ service.NotificationService = (*ssetest.StubNotificationService)(nil)
var _ = context.Background
