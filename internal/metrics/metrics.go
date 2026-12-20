// Package metrics is the Prometheus instrumentation of the blog binary (task 12.1):
// requests, latency and errors of "blog serve", warnings and errors from the log, and the
// duration of "blog generate", which is pushed to a Pushgateway because the command exits
// long before Prometheus could scrape it.
package metrics

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/push"
)

// namespace prefixes every metric of ours: gamehungry_http_requests_total, ...
const namespace = "gamehungry"

// NewRegistry returns a registry with the Go runtime and process collectors (memory, GC,
// goroutines, CPU, open files) and go_build_info. Ours, not the global default registry:
// only what is registered here is exposed.
func NewRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewBuildInfoCollector(),
	)
	return reg
}

// Handler serves the registry in the Prometheus text format (OpenMetrics when asked for).
func Handler(reg *prometheus.Registry) http.Handler {
	return promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		Registry:          reg, // also count our own scrape errors
		EnableOpenMetrics: true,
	})
}

// HTTP holds the request metrics of "blog serve".
type HTTP struct {
	requests *prometheus.CounterVec   // route, method, code
	duration *prometheus.HistogramVec // route, method
	inFlight prometheus.Gauge
}

// NewHTTP registers the request metrics in reg.
func NewHTTP(reg prometheus.Registerer) *HTTP {
	m := &HTTP{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: "http", Name: "requests_total",
			Help: "HTTP requests by route pattern, method and status code. Errors: code=~\"5..\".",
		}, []string{"route", "method", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Subsystem: "http", Name: "request_duration_seconds",
			Help:    "Time to answer an HTTP request, by route pattern and method.",
			Buckets: prometheus.DefBuckets, // 5ms .. 10s: pages take ms, Publish seconds
		}, []string{"route", "method"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Subsystem: "http", Name: "requests_in_flight",
			Help: "HTTP requests being answered right now.",
		}),
	}
	reg.MustRegister(m.requests, m.duration, m.inFlight)
	return m
}

// Middleware counts and times every request. The route label is the ServeMux pattern that
// matched ("/reviews/{slug}/"), never the raw path: one series per route, not per URL, so
// a scanner trying random paths can't create millions of series.
func (m *HTTP) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.inFlight.Inc()
		defer m.inFlight.Dec()
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK} // 200 if WriteHeader is never called

		next.ServeHTTP(sw, r)

		// The muxes inside set r.Pattern on this same request while routing it.
		route, method := routeLabel(r.Pattern), methodLabel(r.Method)
		m.requests.WithLabelValues(route, method, strconv.Itoa(sw.status)).Inc()
		m.duration.WithLabelValues(route, method).Observe(time.Since(start).Seconds())
	})
}

// routeLabel turns a pattern like "GET /reviews/{slug}/" into "/reviews/{slug}/".
// No pattern (rejected before routing, e.g. by the host check) is "unmatched".
func routeLabel(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	if _, path, ok := strings.Cut(pattern, " "); ok {
		return path
	}
	return pattern
}

// methodLabel keeps the standard methods; anything a client invents is "OTHER" (bounded labels).
func methodLabel(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return m
	}
	return "OTHER"
}

// statusWriter remembers the status code a handler sends.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer (flush, deadlines).
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// LogCounter is a slog.Handler that counts warnings and errors by level, then passes every
// record on. It catches errors that never become an HTTP status, like a failed git pull at
// startup, so alerts (12.7) can fire on them.
type LogCounter struct {
	next   slog.Handler
	counts *prometheus.CounterVec
}

// NewLogCounter registers gamehungry_log_messages_total in reg and wraps next.
func NewLogCounter(reg prometheus.Registerer, next slog.Handler) *LogCounter {
	counts := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Name: "log_messages_total",
		Help: "Log records at warning level and above, by level.",
	}, []string{"level"})
	reg.MustRegister(counts)
	for _, l := range []slog.Level{slog.LevelWarn, slog.LevelError} {
		counts.WithLabelValues(levelLabel(l)) // series exist at 0, so rate() works from the start
	}
	return &LogCounter{next: next, counts: counts}
}

func (h *LogCounter) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *LogCounter) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		h.counts.WithLabelValues(levelLabel(r.Level)).Inc()
	}
	return h.next.Handle(ctx, r)
}

func (h *LogCounter) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &LogCounter{next: h.next.WithAttrs(attrs), counts: h.counts}
}

func (h *LogCounter) WithGroup(name string) slog.Handler {
	return &LogCounter{next: h.next.WithGroup(name), counts: h.counts}
}

// levelLabel is "warn" or "error" (levels above error count as error).
func levelLabel(l slog.Level) string {
	if l >= slog.LevelError {
		return "error"
	}
	return "warn"
}

// Generation is the outcome of one "blog generate".
type Generation struct {
	Duration time.Duration
	Pages    int   // HTML files written
	Reviews  int   // published reviews
	Drafts   int   // drafts skipped
	Err      error // nil: success
	At       time.Time
}

// PushGeneration sends one run's outcome to the Pushgateway at url (job "gamehungry_generate").
// Gauges, not histograms: the Pushgateway keeps only the last push, so every value means
// "the last run". It uses POST (Add), which replaces only the metrics sent: a failed run
// updates duration and success but keeps the last success timestamp and page counts.
func PushGeneration(ctx context.Context, url string, g Generation, client push.HTTPDoer) error {
	gauge := func(name, help string, v float64) prometheus.Gauge {
		m := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: namespace, Subsystem: "generate", Name: name, Help: help})
		m.Set(v)
		return m
	}
	success := 0.0
	if g.Err == nil {
		success = 1
	}
	p := push.New(url, "gamehungry_generate").
		Collector(gauge("duration_seconds", "How long the last site generation took.", g.Duration.Seconds())).
		Collector(gauge("success", "1 if the last site generation succeeded, 0 if it failed.", success))
	if g.Err == nil {
		p = p.
			Collector(gauge("last_success_timestamp_seconds", "Unix time of the last successful generation.", float64(g.At.Unix()))).
			Collector(gauge("pages", "HTML pages written by the last successful generation.", float64(g.Pages))).
			Collector(gauge("reviews", "Published reviews in the last successful generation.", float64(g.Reviews))).
			Collector(gauge("drafts_skipped", "Drafts left out of the last successful generation.", float64(g.Drafts)))
	}
	if client != nil {
		p = p.Client(client)
	}
	return p.AddContext(ctx)
}
