package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/RaulC-Pirvan/GameHungry/internal/admin"
	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/generator"
	"github.com/RaulC-Pirvan/GameHungry/internal/media"
	"github.com/RaulC-Pirvan/GameHungry/internal/metrics"
	"github.com/RaulC-Pirvan/GameHungry/internal/publish"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
)

func main() {
	// Prometheus metrics of this process; "serve" exposes them on -metrics-addr.
	reg := metrics.NewRegistry()
	// JSON logs to stdout, so Docker/Loki can collect them; warnings and errors are also counted.
	logger := slog.New(metrics.NewLogCounter(reg, slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))
	slog.SetDefault(logger)

	// No subcommand given: show usage, exit 2 (usage error).
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	// Dispatch to the subcommand; os.Args[2:] are its flags.
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:], reg)
	case "generate":
		err = generate(os.Args[2:])
	case "healthcheck":
		err = healthcheck(os.Args[2:])
	case "hash-password":
		err = hashPassword(os.Stdin, os.Stdout)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}

	// Runtime failure: exit 1.
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// usage prints help to stderr.
func usage() {
	fmt.Fprintln(os.Stderr, `Usage: blog <command> [flags]

Commands:
  serve          run the local preview server, with the admin UI under /admin/
  generate       build the static site
  healthcheck    exit 0 if the server answers /healthz (for Docker)
  hash-password  read a password on stdin, print its bcrypt hash (for ADMIN_PASSWORD_HASH)

Run "blog <command> -h" for command flags.`)
}

// newMux registers all routes; kept separate from serve() so tests can use it.
func newMux(s *site.Site, contentDir string) *http.ServeMux {
	mux := http.NewServeMux()
	reviewsDir := filepath.Join(contentDir, "reviews")
	aboutPath := filepath.Join(contentDir, "about.md")

	// Styled 404 page, with the real 404 status.
	notFound := func(w http.ResponseWriter) {
		s.ServeStatus(w, http.StatusNotFound, "404", site.Page{Title: "Not found"})
	}

	// CSS, fonts and JS from the embedded web/static folder.
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(site.Static())))

	// Home: all reviews, newest first. Content is re-read on every request,
	// so edits show up on refresh. Drafts are included (this is the preview).
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		reviews, err := content.LoadReviews(reviewsDir)
		if err != nil {
			slog.Error("load reviews", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError) // local preview: show the reason
			return
		}
		s.ServePage(w, "home", site.Page{Path: "/", Data: reviews})
	})

	// One review: /reviews/<slug>/ exactly; {slug} is read with r.PathValue.
	mux.HandleFunc("GET /reviews/{slug}/{$}", func(w http.ResponseWriter, r *http.Request) {
		reviews, err := content.LoadReviews(reviewsDir)
		if err != nil {
			slog.Error("load reviews", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		about, err := content.LoadAbout(aboutPath)
		if err != nil {
			slog.Error("load about", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		slug := r.PathValue("slug")
		for _, rv := range reviews {
			if rv.Slug == slug {
				s.ServePage(w, "review", site.Page{
					Title:       rv.Title,
					Description: rv.Verdict,
					Path:        "/reviews/" + rv.Slug + "/",
					Image:       rv.Hero,
					Data:        rv,
					About:       &about,
				})
				return
			}
		}
		notFound(w)
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintln(w, "ok") // nothing useful to do if the client is gone
	})

	// Catch-all: any GET no other route matched. The most specific pattern always wins,
	// so this only gets the leftovers. "GET" keeps 405 working for wrong methods.
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		notFound(w)
	})
	return mux
}

// newHandler puts the parts of "blog serve" behind one router: /admin/... goes to the admin
// UI, /media/... to the media bucket (when there is one), everything else to the preview.
func newHandler(s *site.Site, contentDir, passwordHash string, store media.Store, pub admin.Publisher) (http.Handler, error) {
	adm, err := admin.New(admin.Config{ContentDir: contentDir, PasswordHash: passwordHash, Site: s, Media: store, Publisher: pub})
	if err != nil {
		return nil, err
	}
	root := http.NewServeMux()
	root.Handle("/admin/", adm) // also redirects /admin to /admin/
	if store != nil {
		root.Handle("GET /media/", media.Handler(store)) // uploaded images, for the previews
	}
	root.Handle("/", newMux(s, contentDir))
	return root, nil
}

// mediaStore connects to the media bucket named by MEDIA_BUCKET, or returns nil (uploads off).
// MEDIA_S3_ENDPOINT points it at Floci; credentials and region are the standard AWS_* variables.
func mediaStore(ctx context.Context) (media.Store, error) {
	bucket := os.Getenv("MEDIA_BUCKET")
	if bucket == "" {
		slog.Warn("image uploads disabled: MEDIA_BUCKET is not set")
		return nil, nil // an untyped nil interface (not a nil *media.S3), so store != nil is false
	}
	store, err := media.NewS3(ctx, bucket, os.Getenv("MEDIA_S3_ENDPOINT"))
	if err != nil {
		return nil, err
	}
	slog.Info("media bucket", "bucket", bucket, "endpoint", os.Getenv("MEDIA_S3_ENDPOINT"))
	return store, nil
}

// contentRepo opens the Git clone the admin edits and publishes from (cloned on first start)
// when PUBLISH_REPO names the GitHub repository ("owner/name"). Without it: nil, and
// "serve" uses the -content folder with Publish off.
func contentRepo(ctx context.Context) (*publish.Repo, error) {
	name := os.Getenv("PUBLISH_REPO")
	if name == "" {
		slog.Warn("publishing disabled: PUBLISH_REPO is not set, serving the -content folder")
		return nil, nil
	}
	if owner, repo, ok := strings.Cut(name, "/"); !ok || owner == "" || repo == "" || strings.ContainsAny(repo, "/ ") {
		return nil, fmt.Errorf("PUBLISH_REPO must be owner/name, got %q", name)
	}
	// The token comes from a file (a compose secret), never from the environment: docker
	// inspect shows environment variables.
	var token string
	if f := os.Getenv("PUBLISH_TOKEN_FILE"); f != "" {
		data, err := os.ReadFile(f)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("PUBLISH_TOKEN_FILE: %w", err)
		}
		token = strings.TrimSpace(string(data))
	}
	if token == "" {
		slog.Warn("publishing disabled: no GitHub token (make publish-token)")
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // the first clone downloads the repo
	defer cancel()
	repo, err := publish.Open(ctx, publish.Config{
		Dir:         cmp.Or(os.Getenv("PUBLISH_REPO_DIR"), "repo"),
		RemoteURL:   "https://github.com/" + name + ".git",
		GitHubRepo:  name,
		Token:       token,
		AuthorName:  os.Getenv("PUBLISH_AUTHOR_NAME"),
		AuthorEmail: os.Getenv("PUBLISH_AUTHOR_EMAIL"),
	})
	if err != nil {
		return nil, err
	}
	// Catch up with GitHub. Offline or a conflict only delays this to the next Publish.
	if err := repo.Pull(ctx); err != nil {
		slog.Warn("publish: pull at startup failed", "err", err)
	}
	slog.Info("content repository", "repo", name, "dir", repo.ContentDir(), "can_publish", repo.CanPublish())
	return repo, nil
}

// serve runs the HTTP server (and the metrics server) until SIGINT/SIGTERM, then shuts
// both down gracefully.
func serve(args []string, reg *prometheus.Registry) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	// Loopback by default: "make run" on the host is never reachable from the network.
	// The container passes -addr :8080 (see the Dockerfile): only its published port reaches it.
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on")
	contentDir := fs.String("content", "content", "content directory")
	// Its own listener: Prometheus reaches /metrics without passing the host check, and the
	// metrics never share a port with the admin. Empty disables it.
	metricsAddr := fs.String("metrics-addr", "127.0.0.1:2112", "address for /metrics (empty: off)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Parse templates once at startup; a broken template stops the server here.
	s, err := site.New()
	if err != nil {
		return err
	}
	// The admin password hash comes from the environment (.env via compose), never a flag:
	// flags show up in "ps" and in docker inspect's command line.
	hash := os.Getenv("ADMIN_PASSWORD_HASH")
	if hash == "" {
		slog.Warn("admin login disabled: ADMIN_PASSWORD_HASH is not set (make admin-password)")
	}
	store, err := mediaStore(context.Background())
	if err != nil {
		return err
	}
	repo, err := contentRepo(context.Background())
	if err != nil {
		return err
	}
	var pub admin.Publisher // stays a nil interface without a repo (see mediaStore)
	if repo != nil {
		pub = repo
		*contentDir = repo.ContentDir() // the admin edits the clone, the preview shows it
	}
	handler, err := newHandler(s, *contentDir, hash, store, pub)
	if err != nil {
		return err
	}
	hosts := parseAllowedHosts(os.Getenv("ALLOWED_HOSTS"))

	srv := &http.Server{
		Addr: *addr,
		// Metrics outside the host check: rejected requests are counted too (route "unmatched").
		Handler:           logRequests(metrics.NewHTTP(reg).Middleware(allowHosts(hosts, handler))),
		ReadHeaderTimeout: 5 * time.Second, // guards against slow-header (Slowloris) clients
	}
	servers := []*http.Server{srv}
	if *metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", metrics.Handler(reg))
		servers = append(servers, &http.Server{Addr: *metricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second})
	}

	// Cancelled on Ctrl+C (SIGINT) or docker stop (SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Run the servers in the background; errCh reports if one dies on its own.
	errCh := make(chan error, len(servers))
	for _, s := range servers {
		go func() {
			slog.Info("listening", "addr", s.Addr, "content", *contentDir)
			// ErrServerClosed is the normal result of Shutdown, not a failure.
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("%s: %w", s.Addr, err)
			}
		}()
	}

	// Wait for either a server error or a shutdown signal.
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutdown signal received, draining connections")
	}

	// Give in-flight requests up to 10s to finish (docker stop waits 10s).
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, s := range servers {
		if err := s.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown of %s failed: %w", s.Addr, err)
		}
	}
	slog.Info("server stopped cleanly")
	return nil
}

// generate builds the public static site into --out. Drafts are skipped.
func generate(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	out := fs.String("out", "dist", "output directory (emptied first)")
	contentDir := fs.String("content", "content", "content directory")
	baseURL := fs.String("base-url", "http://localhost:8081", "public site URL, used in sitemap, RSS and link previews")
	pushgateway := fs.String("pushgateway", os.Getenv("PUSHGATEWAY_URL"), "Pushgateway URL for the run's metrics (empty: don't push)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	s, err := site.New()
	if err != nil {
		return err
	}
	s.BaseURL = *baseURL // absolute URLs in og:url, og:image, canonical

	start := time.Now()
	res, err := generator.Generate(s, *contentDir, *out)
	if err != nil {
		err = fmt.Errorf("generate failed:\n%w", err)
	} else if feedErr := generator.WriteFeeds(*contentDir, *out, *baseURL); feedErr != nil {
		// sitemap.xml, robots.txt, feed.xml need absolute URLs, hence --base-url.
		err = fmt.Errorf("feeds failed: %w", feedErr)
	}
	// Failed runs are pushed too: "success 0" is what an alert looks for.
	if *pushgateway != "" {
		pushGeneration(*pushgateway, metrics.Generation{
			Duration: time.Since(start), Pages: res.Pages, Reviews: res.Reviews, Drafts: res.Drafts,
			Err: err, At: time.Now(),
		})
	}
	if err != nil {
		return err
	}

	slog.Info("site generated",
		"out", *out,
		"base_url", *baseURL,
		"pages", res.Pages,
		"reviews", res.Reviews,
		"drafts_skipped", res.Drafts,
		"took_ms", time.Since(start).Milliseconds(),
	)
	return nil
}

// pushGeneration sends a run's metrics to the Pushgateway. Monitoring must never break a
// deploy, so a failed push is only a warning.
func pushGeneration(url string, g metrics.Generation) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := metrics.PushGeneration(ctx, url, g, nil); err != nil {
		slog.Warn("pushing generate metrics failed", "pushgateway", url, "err", err)
		return
	}
	slog.Info("generate metrics pushed", "pushgateway", url)
}

// healthcheck calls /healthz and returns an error unless it answers 200.
// Used by Docker: distroless has no curl, so the binary checks itself.
func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	url := fs.String("url", "http://127.0.0.1:8080/healthz", "health endpoint to call")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Short timeout: a hung server must count as unhealthy, not block forever.
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(*url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() // close error on a read-only body is not actionable

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s returned %d", *url, resp.StatusCode)
	}
	return nil
}

// statusRecorder wraps ResponseWriter to remember the status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the code, then passes it through.
func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logRequests is middleware that logs method, path, status and duration.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK} // 200 if handler never calls WriteHeader

		next.ServeHTTP(rec, r)

		slog.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// hashPassword reads one password from in (a pipe, so it never appears in the shell history
// or in ps) and writes its bcrypt hash to out.
func hashPassword(in io.Reader, out io.Writer) error {
	b, err := io.ReadAll(io.LimitReader(in, 1024))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(b), "\r\n") // "echo" and "read" add a newline
	hash, err := admin.HashPassword([]byte(password))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, hash)
	return err
}
