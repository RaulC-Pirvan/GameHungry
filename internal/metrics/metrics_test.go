package metrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// TestMiddlewareLabels: the route label is the matched pattern, even when it comes from a
// mux nested in another (like /admin/), and methods and codes are recorded.
func TestMiddlewareLabels(t *testing.T) {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /admin/reviews/{slug}/edit", func(w http.ResponseWriter, r *http.Request) {})
	root := http.NewServeMux()
	root.Handle("/admin/", inner)
	root.HandleFunc("GET /reviews/{slug}/", func(w http.ResponseWriter, r *http.Request) {})
	root.HandleFunc("GET /boom", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	m := NewHTTP(NewRegistry())
	h := m.Middleware(root)

	for _, req := range []struct{ method, path string }{
		{"GET", "/reviews/a/"}, {"GET", "/reviews/b/"}, {"GET", "/admin/reviews/a/edit"},
		{"GET", "/boom"}, {"BREW", "/reviews/a/"}, {"GET", "/nothing-here"},
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(req.method, req.path, nil))
	}

	for _, tc := range []struct {
		route, method, code string
		want                float64
	}{
		{"/reviews/{slug}/", "GET", "200", 2}, // two URLs, one series
		{"/admin/reviews/{slug}/edit", "GET", "200", 1},
		{"/boom", "GET", "500", 1},
		{"unmatched", "OTHER", "405", 1}, // invented method: bounded label; the mux's 405 has no pattern
		{"unmatched", "GET", "404", 1},   // nor has its 404 (the real app has a catch-all "GET /")
	} {
		if got := testutil.ToFloat64(m.requests.WithLabelValues(tc.route, tc.method, tc.code)); got != tc.want {
			t.Errorf("requests{%s %s %s} = %v, want %v", tc.route, tc.method, tc.code, got, tc.want)
		}
	}
	if n := testutil.CollectAndCount(m.duration); n != 5 {
		t.Errorf("%d latency series, want 5 (route x method)", n)
	}
	if got := testutil.ToFloat64(m.inFlight); got != 0 {
		t.Errorf("in flight after all requests = %v", got)
	}
}

// TestUnmatched: a request answered before any mux routes it has route "unmatched".
func TestUnmatched(t *testing.T) {
	m := NewHTTP(NewRegistry())
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMisdirectedRequest)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/whatever", nil))
	if got := testutil.ToFloat64(m.requests.WithLabelValues("unmatched", "GET", "421")); got != 1 {
		t.Errorf("unmatched = %v, want 1", got)
	}
}

// TestHandler: /metrics serves our metrics plus the Go runtime and process ones.
func TestHandler(t *testing.T) {
	reg := NewRegistry()
	m := NewHTTP(reg)
	m.Middleware(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	rec := httptest.NewRecorder()
	Handler(reg).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		"gamehungry_http_requests_total{", "gamehungry_http_request_duration_seconds_bucket{",
		"gamehungry_http_requests_in_flight 0", "go_goroutines ", "process_resident_memory_bytes ", "go_build_info{",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics has no %q", want)
		}
	}
}

// TestLogCounter: warnings and errors are counted (also through derived loggers), info is not,
// and every record still reaches the real handler.
func TestLogCounter(t *testing.T) {
	var out strings.Builder
	lc := NewLogCounter(NewRegistry(), slog.NewTextHandler(&out, nil))
	log := slog.New(lc)
	log.Info("fine")
	log.Warn("hmm")
	log.With("component", "publish").Error("bad")
	log.WithGroup("g").Error("bad again")

	if got := testutil.ToFloat64(lc.counts.WithLabelValues("warn")); got != 1 {
		t.Errorf("warn = %v, want 1", got)
	}
	if got := testutil.ToFloat64(lc.counts.WithLabelValues("error")); got != 2 {
		t.Errorf("error = %v, want 2", got)
	}
	if n := strings.Count(out.String(), "\n"); n != 4 {
		t.Errorf("%d lines logged, want 4", n)
	}
}

// pushed records what the fake Pushgateway received.
type pushed struct{ method, path, body string }

func fakePushgateway(t *testing.T) (*httptest.Server, *[]pushed) {
	t.Helper()
	var got []pushed
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, pushed{r.Method, r.URL.Path, string(b)})
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

// TestPushGeneration: a success pushes every gauge; a failure pushes only duration and
// success=0 with POST, so the Pushgateway keeps the last success timestamp and counts.
func TestPushGeneration(t *testing.T) {
	srv, got := fakePushgateway(t)
	at := time.Unix(1_800_000_000, 0)
	ok := Generation{Duration: 1500 * time.Millisecond, Pages: 12, Reviews: 3, Drafts: 1, At: at}
	if err := PushGeneration(context.Background(), srv.URL, ok, nil); err != nil {
		t.Fatal(err)
	}
	failed := Generation{Duration: 200 * time.Millisecond, Err: errors.New("bad review"), At: at}
	if err := PushGeneration(context.Background(), srv.URL, failed, nil); err != nil {
		t.Fatal(err)
	}

	if len(*got) != 2 {
		t.Fatalf("%d pushes, want 2", len(*got))
	}
	for _, p := range *got {
		if p.method != http.MethodPost || p.path != "/metrics/job/gamehungry_generate" {
			t.Errorf("push %s %s, want POST /metrics/job/gamehungry_generate", p.method, p.path)
		}
	}
	// The body is protobuf-delimited; metric names and help texts appear in it as plain strings.
	for _, want := range []string{"gamehungry_generate_duration_seconds", "gamehungry_generate_success",
		"gamehungry_generate_last_success_timestamp_seconds", "gamehungry_generate_pages", "gamehungry_generate_drafts_skipped"} {
		if !strings.Contains((*got)[0].body, want) {
			t.Errorf("success push has no %s", want)
		}
	}
	for _, unwanted := range []string{"last_success_timestamp_seconds", "gamehungry_generate_pages"} {
		if strings.Contains((*got)[1].body, unwanted) {
			t.Errorf("failure push overwrites %s", unwanted)
		}
	}
}

// TestPushGenerationUnreachable: a dead Pushgateway is an error for the caller to log.
func TestPushGenerationUnreachable(t *testing.T) {
	srv, _ := fakePushgateway(t)
	srv.Close()
	if err := PushGeneration(context.Background(), srv.URL, Generation{At: time.Now()}, nil); err == nil {
		t.Error("push to a closed server succeeded")
	}
}
