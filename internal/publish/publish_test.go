package publish

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// TestMain serves file:// remotes inside the test process: go-git would otherwise run the
// git binary, which the CI image doesn't have.
func TestMain(m *testing.M) {
	client.InstallProtocol("file", server.NewClient(server.NewFilesystemLoader(osfs.New(""))))
	os.Exit(m.Run())
}

// fakeGitHub is the part of the GitHub API that Publish uses, in memory.
type fakeGitHub struct {
	mu        sync.Mutex
	open      []PullRequest // open pull requests of the publish branch
	calls     []string      // "METHOD path"
	titles    []string      // titles sent on create/update
	autoMerge string        // GraphQL error to return; "" = success
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer test-token" {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/pulls":
		if r.URL.Query().Get("head") != "owner:content/publish" || r.URL.Query().Get("base") != "main" {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(f.open)
	case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/pulls":
		f.titles = append(f.titles, in["title"].(string))
		pr := PullRequest{Number: 7, URL: "https://github.com/owner/repo/pull/7", NodeID: "PR_7"}
		f.open = append(f.open, pr)
		_ = json.NewEncoder(w).Encode(pr)
	case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/pulls/7":
		f.titles = append(f.titles, in["title"].(string))
		_ = json.NewEncoder(w).Encode(f.open[0])
	case r.Method == http.MethodPost && r.URL.Path == "/graphql":
		if f.autoMerge != "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"message": f.autoMerge}}})
			return
		}
		f.open[0].AutoMerge = &struct {
			MergeMethod string `json:"merge_method"`
		}{"SQUASH"}
		_, _ = io.WriteString(w, `{"data":{}}`)
	default:
		http.NotFound(w, r)
	}
}

// fixture is an "origin" bare repository with one commit on main, the admin's clone of it,
// and a fake GitHub API.
type fixture struct {
	t      *testing.T
	origin string
	repo   *Repo
	gh     *fakeGitHub
}

func newFixture(t *testing.T, token string) *fixture {
	t.Helper()
	tmp := t.TempDir()
	f := &fixture{t: t, origin: filepath.Join(tmp, "origin.git"), gh: &fakeGitHub{}}
	if _, err := git.PlainInit(f.origin, true); err != nil {
		t.Fatal(err)
	}
	// The first commit is made in a scratch repo and pushed, like a developer would.
	f.pushToMain(map[string]string{
		"README.md":                  "readme\n",
		"content/about.md":           "about\n",
		"content/reviews/alpha.md":   "alpha v1\n",
		"content/reviews/bravo.md":   "bravo v1\n",
		"content/reviews/charlie.md": "charlie v1\n",
	}, true)
	api := httptest.NewServer(f.gh)
	t.Cleanup(api.Close)

	dir := filepath.Join(tmp, "clone")
	if err := os.Mkdir(dir, 0o755); err != nil { // an empty folder, like a new Docker volume
		t.Fatal(err)
	}
	r, err := Open(context.Background(), Config{
		Dir: dir, RemoteURL: "file://" + f.origin, GitHubRepo: "owner/repo",
		Token: token, APIURL: api.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.repo = r
	return f
}

// pushToMain commits files (content "" deletes) on top of origin's main, as GitHub would
// when a pull request is merged or someone pushes.
func (f *fixture) pushToMain(files map[string]string, initial bool) plumbing.Hash {
	f.t.Helper()
	dir := f.t.TempDir()
	var repo *git.Repository
	var err error
	if initial {
		repo, err = git.PlainInit(dir, false)
		if err == nil {
			// The first commit goes on "main", whatever the library's default branch is.
			err = repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main")))
		}
		if err == nil {
			_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"file://" + f.origin}})
		}
	} else {
		repo, err = git.PlainClone(dir, false, &git.CloneOptions{URL: "file://" + f.origin, ReferenceName: plumbing.NewBranchReferenceName("main")})
	}
	if err != nil {
		f.t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	for p, data := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if data == "" {
			if _, err := wt.Remove(p); err != nil {
				f.t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			f.t.Fatal(err)
		}
		if _, err := wt.Add(p); err != nil {
			f.t.Fatal(err)
		}
	}
	sig := &object.Signature{Name: "dev", Email: "dev@example.invalid", When: time.Now()}
	h, err := wt.Commit("change", &git.CommitOptions{Author: sig})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := repo.Push(&git.PushOptions{RemoteName: "origin"}); err != nil {
		f.t.Fatal(err)
	}
	return h
}

// write changes a file in the admin's clone ("" deletes it), like Save and Delete do.
func (f *fixture) write(p, data string) {
	f.t.Helper()
	full := filepath.Join(f.repo.cfg.Dir, filepath.FromSlash(p))
	var err error
	if data == "" {
		err = os.Remove(full)
	} else {
		err = os.WriteFile(full, []byte(data), 0o644)
	}
	if err != nil {
		f.t.Fatal(err)
	}
}

// read returns a file of the admin's clone, or "" if it doesn't exist.
func (f *fixture) read(p string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.repo.cfg.Dir, filepath.FromSlash(p)))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

// originFile returns a file of origin's branch, or "" if the branch or file doesn't exist.
func (f *fixture) originFile(branch, p string) string {
	f.t.Helper()
	repo, err := git.PlainOpen(f.origin)
	if err != nil {
		f.t.Fatal(err)
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return ""
	}
	c, _ := repo.CommitObject(ref.Hash())
	file, err := c.File(p)
	if err != nil {
		return ""
	}
	s, _ := file.Contents()
	return s
}

// originRef returns the commit a branch of origin points at (zero if missing).
func (f *fixture) originRef(branch string) plumbing.Hash {
	repo, _ := git.PlainOpen(f.origin)
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return plumbing.ZeroHash
	}
	return ref.Hash()
}

// kinds summarizes Changes as "path:kind" strings.
func (f *fixture) kinds() []string {
	f.t.Helper()
	cs, err := f.repo.Changes()
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, c.Path+":"+c.Kind)
	}
	return out
}

func TestOpenClonesIntoEmptyFolder(t *testing.T) {
	f := newFixture(t, "")
	if got := f.read("content/reviews/alpha.md"); got != "alpha v1\n" {
		t.Fatalf("clone has %q", got)
	}
	if got := f.repo.ContentDir(); got != filepath.Join(f.repo.cfg.Dir, "content") {
		t.Errorf("ContentDir = %s", got)
	}
	if f.repo.CanPublish() {
		t.Error("CanPublish without a token")
	}
	// Opening again reuses the clone (no second clone into a non-empty folder).
	if _, err := Open(context.Background(), f.repo.cfg); err != nil {
		t.Fatal(err)
	}
}

func TestChangesListsContentOnly(t *testing.T) {
	f := newFixture(t, "")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	f.write("content/reviews/delta.md", "new\n")
	f.write("content/about.md", "")
	f.write("README.md", "edited outside content\n")
	want := []string{"content/about.md:deleted", "content/reviews/alpha.md:modified", "content/reviews/delta.md:added"}
	if got := f.kinds(); !slices.Equal(got, want) {
		t.Errorf("Changes = %v, want %v", got, want)
	}
}

func TestPublishPushesBranchAndOpensPullRequest(t *testing.T) {
	f := newFixture(t, "test-token")
	mainBefore := f.originRef("main")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	f.write("content/reviews/delta.md", "new\n")
	f.write("content/about.md", "")

	res, err := f.repo.Publish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pushed || !res.AutoMerge || res.PR.Number != 7 {
		t.Errorf("result = %+v", res)
	}
	// The branch has the changes on top of main; main itself is untouched.
	if f.originRef("main") != mainBefore {
		t.Error("main moved on origin")
	}
	for p, want := range map[string]string{
		"content/reviews/alpha.md": "alpha v2\n", "content/reviews/delta.md": "new\n",
		"content/about.md": "", "content/reviews/bravo.md": "bravo v1\n",
	} {
		if got := f.originFile("content/publish", p); got != want {
			t.Errorf("branch %s = %q, want %q", p, got, want)
		}
	}
	repo, _ := git.PlainOpen(f.origin)
	c, _ := repo.CommitObject(f.originRef("content/publish"))
	if len(c.ParentHashes) != 1 || c.ParentHashes[0] != mainBefore {
		t.Errorf("publish commit parents = %v, want [%s]", c.ParentHashes, mainBefore)
	}
	if !strings.HasPrefix(c.Message, "content: delete about, update alpha, add delta\n") {
		t.Errorf("commit message = %q", c.Message)
	}
	// Locally the edits stay uncommitted, now marked as sent.
	cs, _ := f.repo.Changes()
	if len(cs) != 3 || !cs[0].Sent || !cs[1].Sent || !cs[2].Sent {
		t.Errorf("Changes after publish = %+v", cs)
	}
	head, _ := f.repo.repo.Head()
	if head.Hash() != mainBefore {
		t.Error("local main moved")
	}
	if f.repo.Last() != res {
		t.Error("Last() is not the result")
	}
}

func TestPublishAgainUpdatesThePullRequest(t *testing.T) {
	f := newFixture(t, "test-token")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	if _, err := f.repo.Publish(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Same content again: nothing new to push, the pull request is only refreshed.
	res, err := f.repo.Publish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Pushed {
		t.Error("pushed the same content twice")
	}
	// A new edit replaces the branch: still one pull request, now with both files.
	f.write("content/reviews/bravo.md", "bravo v2\n")
	if res, err = f.repo.Publish(context.Background()); err != nil || !res.Pushed {
		t.Fatalf("Publish = %+v, %v", res, err)
	}
	if got := f.originFile("content/publish", "content/reviews/bravo.md"); got != "bravo v2\n" {
		t.Errorf("branch bravo = %q", got)
	}
	if got := f.originFile("content/publish", "content/reviews/alpha.md"); got != "alpha v2\n" {
		t.Errorf("branch alpha = %q", got)
	}
	wantTitles := []string{"content: update alpha", "content: update alpha", "content: update alpha, update bravo"}
	if !slices.Equal(f.gh.titles, wantTitles) {
		t.Errorf("titles = %v, want %v", f.gh.titles, wantTitles)
	}
}

func TestPullAfterMergeClearsChanges(t *testing.T) {
	f := newFixture(t, "test-token")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	if _, err := f.repo.Publish(context.Background()); err != nil {
		t.Fatal(err)
	}
	merged := f.pushToMain(map[string]string{"content/reviews/alpha.md": "alpha v2\n"}, false) // the squash merge
	if err := f.repo.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.kinds(); len(got) != 0 {
		t.Errorf("changes after merge = %v", got)
	}
	head, _ := f.repo.repo.Head()
	if head.Hash() != merged {
		t.Errorf("HEAD = %s, want %s", head.Hash(), merged)
	}
}

func TestPullTakesOtherFilesAndKeepsLocalEdits(t *testing.T) {
	f := newFixture(t, "")
	f.write("content/reviews/alpha.md", "alpha local\n")
	f.pushToMain(map[string]string{
		"content/reviews/bravo.md":   "bravo from github\n",
		"content/reviews/charlie.md": "",
		"content/reviews/echo.md":    "echo\n",
		"README.md":                  "readme v2\n",
	}, false)
	if err := f.repo.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"content/reviews/alpha.md": "alpha local\n", "content/reviews/bravo.md": "bravo from github\n",
		"content/reviews/charlie.md": "", "content/reviews/echo.md": "echo\n", "README.md": "readme v2\n",
	} {
		if got := f.read(p); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}
	if got := f.kinds(); !slices.Equal(got, []string{"content/reviews/alpha.md:modified"}) {
		t.Errorf("changes = %v", got)
	}
}

func TestConflictStopsEverythingAndDiscardResolves(t *testing.T) {
	f := newFixture(t, "test-token")
	f.write("content/reviews/alpha.md", "alpha local\n")
	f.write("content/reviews/bravo.md", "bravo local\n")
	f.pushToMain(map[string]string{"content/reviews/alpha.md": "alpha github\n", "README.md": "readme v2\n"}, false)

	_, err := f.repo.Publish(context.Background())
	var conflict *ConflictError
	if !errors.As(err, &conflict) || !slices.Equal(conflict.Files, []string{"content/reviews/alpha.md"}) {
		t.Fatalf("Publish err = %v, want a conflict on alpha", err)
	}
	// Nothing changed: no branch, no API call, files as they were (README not pulled either).
	if f.originRef("content/publish") != plumbing.ZeroHash || len(f.gh.calls) != 0 {
		t.Error("something was published")
	}
	if f.read("content/reviews/alpha.md") != "alpha local\n" || f.read("README.md") != "readme\n" {
		t.Error("files changed by a failed pull")
	}

	if err := f.repo.Discard(context.Background(), []string{"content/reviews/alpha.md"}); err != nil {
		t.Fatal(err)
	}
	if got := f.read("content/reviews/alpha.md"); got != "alpha github\n" {
		t.Errorf("alpha after discard = %q", got)
	}
	if got := f.kinds(); !slices.Equal(got, []string{"content/reviews/bravo.md:modified"}) {
		t.Errorf("changes after discard = %v", got)
	}
	if _, err := f.repo.Publish(context.Background()); err != nil {
		t.Fatalf("Publish after discard: %v", err)
	}
}

func TestEditedAgainAfterMergeIsNotAConflict(t *testing.T) {
	f := newFixture(t, "test-token")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	if _, err := f.repo.Publish(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.write("content/reviews/alpha.md", "alpha v3\n") // edited while the pull request waits
	f.pushToMain(map[string]string{"content/reviews/alpha.md": "alpha v2\n"}, false)
	if err := f.repo.Pull(context.Background()); err != nil {
		t.Fatalf("Pull = %v, want no conflict", err)
	}
	if got := f.read("content/reviews/alpha.md"); got != "alpha v3\n" {
		t.Errorf("alpha = %q, want the newer local edit", got)
	}
	cs, _ := f.repo.Changes()
	if len(cs) != 1 || cs[0].Sent {
		t.Errorf("changes = %+v, want alpha modified and not sent", cs)
	}
}

func TestPublishWithoutTokenOrChanges(t *testing.T) {
	f := newFixture(t, "")
	f.write("content/reviews/alpha.md", "alpha v2\n")
	if _, err := f.repo.Publish(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("no token: err = %v", err)
	}
	g := newFixture(t, "test-token")
	if _, err := g.repo.Publish(context.Background()); !errors.Is(err, ErrNoChange) {
		t.Errorf("no change: err = %v", err)
	}
}

func TestAutoMergeRefusedIsANote(t *testing.T) {
	f := newFixture(t, "test-token")
	f.gh.autoMerge = "Auto merge is not allowed for this repository"
	f.write("content/reviews/alpha.md", "alpha v2\n")
	res, err := f.repo.Publish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.AutoMerge || res.Note != f.gh.autoMerge || !res.Pushed {
		t.Errorf("result = %+v", res)
	}
}

func TestDiscardOnlyListedChanges(t *testing.T) {
	f := newFixture(t, "")
	f.write("content/reviews/delta.md", "new\n")
	for _, p := range []string{"content/reviews/alpha.md", "../outside", "README.md"} {
		if err := f.repo.Discard(context.Background(), []string{p}); err == nil {
			t.Errorf("Discard(%q) succeeded", p)
		}
	}
	// Discarding an added file removes it.
	if err := f.repo.Discard(context.Background(), []string{"content/reviews/delta.md"}); err != nil {
		t.Fatal(err)
	}
	if f.read("content/reviews/delta.md") != "" {
		t.Error("added file still there")
	}
}

func TestDescribe(t *testing.T) {
	title, body := describe([]Change{
		{Path: "content/reviews/a.md", Kind: Added}, {Path: "content/reviews/b.md", Kind: Modified},
	})
	if title != "content: add a, update b" {
		t.Errorf("title = %q", title)
	}
	if !strings.Contains(body, "- added `content/reviews/a.md`\n- modified `content/reviews/b.md`\n") {
		t.Errorf("body = %q", body)
	}
	many := make([]Change, 4)
	for i := range many {
		many[i] = Change{Path: "content/reviews/x.md", Kind: Modified}
	}
	if title, _ := describe(many); title != "content: publish 4 changes" {
		t.Errorf("title for 4 = %q", title)
	}
}
