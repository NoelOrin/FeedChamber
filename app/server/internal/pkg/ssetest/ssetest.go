package ssetest

// Handler-level tests for the feedchamber_sse_connections{channel} gauge
// (openspec change 2026-10-13-build-observability, task 9.5).
//
// Both Stream implementations increment the gauge right before entering their
// event loop and `defer` the decrement, so the observable contract is:
//
//	stream established  -> gauge(channel) == 1
//	client goes away    -> gauge(channel) == 0
//
// The gauge is process-global, so every assertion polls for the expected value
// with a timeout instead of sampling once: a connection that is closing still
// shows 1 for a few milliseconds after the client disconnects.

import (
	"bufio"
	"context"
	engagement "feedchamber/internal/engagement/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"feedchamber/internal/metrics"
	"feedchamber/internal/model"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
	dto "github.com/prometheus/client_model/go"
)

const (
	SSETestUserID    = "u1"
	SSEGaugeTimeout  = 2 * time.Second
	SSEGaugePoll     = 10 * time.Millisecond
	SSEStreamTimeout = 5 * time.Second
)

// NewSSETestApp mounts one SSE handler on a fresh Iris app behind a stub auth
// middleware that injects the user the gateway would normally resolve. The Iris
// logger is silenced so stream teardown does not pollute -v output.
func NewSSETestApp(t *testing.T, path string, stream func(iris.Context)) *httptest.Server {
	t.Helper()

	app := iris.New()
	app.Logger().SetLevel("disable")
	app.Post(path, func(ctx iris.Context) {
		ctx.Values().Set(pkg.CtxUserID, SSETestUserID)
		ctx.Next()
	}, stream)
	if err := app.Build(); err != nil {
		t.Fatalf("build iris app: %v", err)
	}

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	return srv
}

// sseGaugeValue reads the current value of the labelled gauge.
//
// This is what prometheus/testutil.ToFloat64 does, inlined because testutil
// pulls in an extra module requirement (kylelemons/godebug) that is not in
// go.mod, and adding it would mean touching the module file for a test-only
// dependency.
func sseGaugeValue(t *testing.T, channel string) float64 {
	t.Helper()

	var m dto.Metric
	if err := metrics.SSEConnections.WithLabelValues(channel).Write(&m); err != nil {
		t.Fatalf("read SSE gauge %q: %v", channel, err)
	}
	return m.GetGauge().GetValue()
}

// WaitSSEGauge polls the labelled gauge until it reaches want or times out.
func WaitSSEGauge(t *testing.T, channel string, want float64) {
	t.Helper()

	deadline := time.Now().Add(SSEGaugeTimeout)
	var got float64
	for {
		got = sseGaugeValue(t, channel)
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("SSE gauge %q = %v, want %v after %s", channel, got, want, SSEGaugeTimeout)
		}
		time.Sleep(SSEGaugePoll)
	}
}

// SSEStream is an open SSE response: the POST has been answered and the body is
// being read incrementally.
type SSEStream struct {
	t      *testing.T
	resp   *http.Response
	body   *bufio.Reader
	cancel context.CancelFunc
}

// StartSSEStream performs the POST in a goroutine and waits for the handler's
// first flushed byte.
//
// Waiting for headers is the first synchronisation point: net/http only sends
// them once the handler flushes an event, so headers arriving means the handler
// is already inside its loop. Some handlers have nothing to say on connect
// (realtime only writes on a message or the 15s heartbeat), so kick is retried
// every 25ms until the response shows up — a retry loop rather than a fixed
// sleep, because the subscription is registered asynchronously inside the
// handler while the gauge is incremented before it.
func StartSSEStream(t *testing.T, srv *httptest.Server, path, body string, kick func()) *SSEStream {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+path, strings.NewReader(body))
	if err != nil {
		cancel()
		t.Fatalf("build SSE request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	type result struct {
		resp *http.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, doErr := http.DefaultClient.Do(req)
		done <- result{resp: resp, err: doErr}
	}()

	timeout := time.NewTimer(SSEStreamTimeout)
	defer timeout.Stop()
	kickTick := time.NewTicker(25 * time.Millisecond)
	defer kickTick.Stop()

	var res result
waitHeaders:
	for {
		select {
		case res = <-done:
			break waitHeaders
		case <-kickTick.C:
			if kick != nil {
				kick()
			}
		case <-timeout.C:
			cancel()
			t.Fatalf("timed out after %s waiting for SSE headers from %s", SSEStreamTimeout, path)
		}
	}

	if res.err != nil {
		cancel()
		t.Fatalf("SSE request %s: %v", path, res.err)
	}
	if res.resp.StatusCode != http.StatusOK {
		_ = res.resp.Body.Close()
		cancel()
		t.Fatalf("SSE request %s: status = %d, want %d", path, res.resp.StatusCode, http.StatusOK)
	}

	stream := &SSEStream{t: t, resp: res.resp, body: bufio.NewReader(res.resp.Body), cancel: cancel}
	t.Cleanup(stream.Close)
	return stream
}

// NextEvent returns the payload of the next `data:` line, skipping ids, event
// names and blank separator lines.
func (s *SSEStream) NextEvent() string {
	s.t.Helper()

	type line struct {
		text string
		err  error
	}
	lines := make(chan line, 1)
	go func() {
		for {
			text, err := s.body.ReadString('\n')
			if err != nil {
				lines <- line{err: err}
				return
			}
			text = strings.TrimRight(text, "\r\n")
			if payload, ok := strings.CutPrefix(text, "data: "); ok {
				lines <- line{text: payload}
				return
			}
		}
	}()

	select {
	case got := <-lines:
		if got.err != nil {
			s.t.Fatalf("read SSE event: %v", got.err)
		}
		return got.text
	case <-time.After(SSEGaugeTimeout):
		s.t.Fatalf("timed out after %s waiting for an SSE event", SSEGaugeTimeout)
		return ""
	}
}

// close disconnects the client, which is what makes the server-side
// request context fire and both handlers return through their deferred Dec.
func (s *SSEStream) Close() {
	s.cancel()
	_ = s.resp.Body.Close()
}

// stubNotificationService implements just enough of engagement.NotificationService
// for the stream: CountUnread supplies the initial `data: {"unread":N}` frame.
type StubNotificationService struct {
	Unread int64
}

var _ engagement.NotificationService = (*StubNotificationService)(nil)

func (s *StubNotificationService) Create(context.Context, string, string, string, string, string) error {
	return nil
}

func (s *StubNotificationService) List(context.Context, string, int, int) ([]model.Notification, error) {
	return nil, nil
}

func (s *StubNotificationService) ListFiltered(context.Context, string, int, int, string, string) ([]model.Notification, int64, error) {
	return nil, 0, nil
}

func (s *StubNotificationService) CountByUser(context.Context, string) (int64, error) {
	return s.Unread, nil
}

func (s *StubNotificationService) CountUnread(context.Context, string) (int64, error) {
	return s.Unread, nil
}

func (s *StubNotificationService) MarkRead(context.Context, string, string) error {
	return nil
}

func (s *StubNotificationService) MarkAllRead(context.Context, string) error {
	return nil
}

func (s *StubNotificationService) Delete(context.Context, string, string) error {
	return nil
}
