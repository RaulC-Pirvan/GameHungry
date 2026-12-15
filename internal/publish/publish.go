// Package publish keeps the admin's own clone of the repository and publishes the content
// edited in it (task 11.10). Publish is: pull (fast-forward to origin/main, keeping local
// edits), commit every change under content/, force-push that commit to one branch
// (content/publish) and open or update a pull request with auto-merge. The rest is CI:
// Jenkins checks the pull request, GitHub squash-merges it when green, the main build deploys.
//
// Local edits stay uncommitted on main until the pull request is merged: the next pull
// brings them back from GitHub and they stop being changes. main is never committed to
// locally, so pulling is always a fast-forward.
package publish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// ContentPrefix is the only folder Publish commits; everything else in the clone is GitHub's.
const ContentPrefix = "content/"

// Errors the admin turns into messages.
var (
	ErrDisabled = errors.New("publishing is disabled: no GitHub token (make publish-token)")
	ErrNoChange = errors.New("nothing to publish")
)

// ConflictError lists files changed both here and on GitHub since the last pull.
// Nothing was pulled, committed or pushed.
type ConflictError struct {
	Files []string // repo paths, sorted
}

func (e *ConflictError) Error() string {
	return "changed both here and on GitHub: " + strings.Join(e.Files, ", ")
}

// Change kinds, as the admin shows them.
const (
	Added    = "added"
	Modified = "modified"
	Deleted  = "deleted"
)

// Change is one uncommitted file under content/.
type Change struct {
	Path string // repo path with "/", e.g. content/reviews/x.md
	Kind string // Added, Modified or Deleted
	Sent bool   // already in the pushed publish branch, exactly as it is now
}

// PullRequest is the part of GitHub's pull request the admin shows.
type PullRequest struct {
	Number    int    `json:"number"`
	URL       string `json:"html_url"`
	NodeID    string `json:"node_id"` // GraphQL id, for enabling auto-merge
	AutoMerge *struct {
		MergeMethod string `json:"merge_method"`
	} `json:"auto_merge"` // nil: auto-merge off
}

// Result is what the last Publish did.
type Result struct {
	Changes   []Change
	PR        PullRequest
	Pushed    bool   // false: the branch already had these exact changes
	AutoMerge bool   // GitHub merges by itself when the checks pass
	Note      string // why auto-merge is off, when it is
	At        time.Time
}

// Config says where the clone lives and where it publishes to.
type Config struct {
	Dir         string       // the clone (a Docker volume); cloned on first start
	RemoteURL   string       // e.g. https://github.com/<owner>/<repo>.git
	GitHubRepo  string       // "<owner>/<repo>", for the API
	Base        string       // branch the site is built from; default "main"
	Branch      string       // branch Publish pushes to; default "content/publish"
	Token       string       // contents + pull requests: write; empty disables Publish
	AuthorName  string       // commit author; default "GameHungry admin"
	AuthorEmail string       // default "admin@gamehungry.invalid"
	APIURL      string       // GitHub API; default https://api.github.com (tests: httptest)
	HTTPClient  *http.Client // for the API; default has a 30s timeout
}

// Repo is the admin's clone. Every method is safe for concurrent use: one Git operation at a time.
type Repo struct {
	cfg  Config
	mu   sync.Mutex
	repo *git.Repository
	last *Result // last successful Publish since start; nil before
}

// Open opens the clone in cfg.Dir, cloning cfg.RemoteURL (only the base branch) when the
// folder has no repository yet. An empty folder is fine: that is a new Docker volume.
func Open(ctx context.Context, cfg Config) (*Repo, error) {
	if cfg.Dir == "" || cfg.RemoteURL == "" {
		return nil, errors.New("publish: Dir and RemoteURL are required")
	}
	if cfg.Base == "" {
		cfg.Base = "main"
	}
	if cfg.Branch == "" {
		cfg.Branch = "content/publish"
	}
	if cfg.AuthorName == "" {
		cfg.AuthorName = "GameHungry admin"
	}
	if cfg.AuthorEmail == "" {
		cfg.AuthorEmail = "admin@gamehungry.invalid"
	}
	if cfg.APIURL == "" {
		cfg.APIURL = "https://api.github.com"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	r := &Repo{cfg: cfg}

	repo, err := git.PlainOpen(cfg.Dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		slog.Info("publish: cloning", "url", cfg.RemoteURL, "branch", cfg.Base, "dir", cfg.Dir)
		repo, err = git.PlainCloneContext(ctx, cfg.Dir, false, &git.CloneOptions{
			URL:           cfg.RemoteURL,
			Auth:          r.auth(),
			ReferenceName: plumbing.NewBranchReferenceName(cfg.Base),
			SingleBranch:  true,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("publish: open %s: %w", cfg.Dir, err)
	}
	r.repo = repo
	return r, nil
}

// ContentDir is the content/ folder inside the clone: what the preview and the admin edit.
func (r *Repo) ContentDir() string {
	return filepath.Join(r.cfg.Dir, "content")
}

// CanPublish reports whether Publish has a token to push with.
func (r *Repo) CanPublish() bool {
	return r.cfg.Token != ""
}

// Last returns the last successful Publish since the server started, or nil.
func (r *Repo) Last() *Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Changes lists the uncommitted files under content/, sorted by path. No network.
func (r *Repo) Changes() ([]Change, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.changes()
}

// Pull fetches the base branch and fast-forwards to it, keeping local edits. A file changed
// both here and on GitHub stops the pull with a *ConflictError (nothing is changed then).
func (r *Repo) Pull(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pull(ctx)
}

// Publish pulls, commits every change under content/ and pushes it as the publish pull request.
func (r *Repo) Publish(ctx context.Context) (*Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.CanPublish() {
		return nil, ErrDisabled
	}
	if err := r.pull(ctx); err != nil {
		return nil, err
	}
	changes, err := r.changes()
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, ErrNoChange
	}

	pushed, err := r.commitAndPush(ctx, changes)
	if err != nil {
		return nil, err
	}
	title, body := describe(changes)
	pr, err := r.ensurePullRequest(ctx, title, body)
	if err != nil {
		return nil, err
	}
	res := &Result{Changes: changes, PR: *pr, Pushed: pushed, AutoMerge: pr.AutoMerge != nil, At: time.Now()}
	if !res.AutoMerge {
		// Not fatal: the pull request exists and can be merged by hand.
		if err := r.enableAutoMerge(ctx, pr); err != nil {
			res.Note = err.Error()
			slog.Warn("publish: auto-merge not enabled", "pr", pr.Number, "err", err)
		} else {
			res.AutoMerge = true
		}
	}
	for i := range res.Changes {
		res.Changes[i].Sent = true
	}
	r.last = res
	slog.Info("publish: done", "pr", pr.Number, "changes", len(changes), "pushed", pushed, "auto_merge", res.AutoMerge)
	return res, nil
}

// Discard throws away the local edits of the given files under content/ (back to the last
// pulled version), then pulls. It resolves a conflict in GitHub's favour.
func (r *Repo) Discard(ctx context.Context, paths []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	changes, err := r.changes()
	if err != nil {
		return err
	}
	tree, _, err := r.headTree()
	if err != nil {
		return err
	}
	for _, p := range paths {
		// Only a listed change: the path comes from a form and must not reach anything else.
		if !slices.ContainsFunc(changes, func(c Change) bool { return c.Path == p }) {
			return fmt.Errorf("%s has no local change", p)
		}
		if err := r.restore(tree, p); err != nil {
			return err
		}
		slog.Info("publish: discarded local change", "path", p)
	}
	return r.pull(ctx)
}

// auth returns the token as HTTP basic auth for GitHub, or nil (public clone, tests).
func (r *Repo) auth() transport.AuthMethod {
	if r.cfg.Token == "" || !strings.HasPrefix(r.cfg.RemoteURL, "https://") {
		return nil
	}
	// GitHub ignores the user name for tokens; this one is the documented convention.
	return &githttp.BasicAuth{Username: "x-access-token", Password: r.cfg.Token}
}

// changes is Changes without the lock.
func (r *Repo) changes() ([]Change, error) {
	wt, err := r.repo.Worktree()
	if err != nil {
		return nil, err
	}
	status, err := wt.Status() // honours .gitignore
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	sent, err := r.sentTree()
	if err != nil {
		return nil, err
	}
	var out []Change
	for p, s := range status {
		if !strings.HasPrefix(p, ContentPrefix) {
			continue
		}
		c := Change{Path: p}
		switch s.Worktree {
		case git.Untracked:
			c.Kind = Added
		case git.Deleted:
			c.Kind = Deleted
		case git.Modified:
			c.Kind = Modified
		default:
			continue // unmodified
		}
		if sent != nil {
			c.Sent, err = r.sameAs(sent, p)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// pull is Pull without the lock.
func (r *Repo) pull(ctx context.Context) error {
	base := r.cfg.Base
	err := r.repo.FetchContext(ctx, &git.FetchOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{config.RefSpec("+refs/heads/" + base + ":refs/remotes/origin/" + base)},
		Auth:       r.auth(),
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return fmt.Errorf("git fetch: %w", err)
	}
	remoteRef, err := r.repo.Reference(plumbing.NewRemoteReferenceName("origin", base), true)
	if err != nil {
		return fmt.Errorf("origin/%s: %w", base, err)
	}
	headTree, headCommit, err := r.headTree()
	if err != nil {
		return err
	}
	if headCommit.Hash == remoteRef.Hash() {
		return nil // up to date
	}
	remoteCommit, err := r.repo.CommitObject(remoteRef.Hash())
	if err != nil {
		return err
	}
	// main is never committed to here, so GitHub's main must contain ours.
	if ok, err := headCommit.IsAncestor(remoteCommit); err != nil || !ok {
		return fmt.Errorf("local %s (%s) is not behind origin/%s: %v", base, headCommit.Hash, base, err)
	}
	remoteTree, err := remoteCommit.Tree()
	if err != nil {
		return err
	}
	diff, err := object.DiffTreeWithOptions(ctx, headTree, remoteTree, &object.DiffTreeOptions{})
	if err != nil {
		return err
	}
	local, err := r.changes()
	if err != nil {
		return err
	}
	sent, err := r.sentTree()
	if err != nil {
		return err
	}

	// Sort GitHub's changes: ours to keep, theirs to take, or a conflict.
	var take, conflicts []string
	for _, ch := range diff {
		p := ch.To.Name
		if p == "" {
			p = ch.From.Name // deleted on GitHub
		}
		if !slices.ContainsFunc(local, func(c Change) bool { return c.Path == p }) {
			take = append(take, p)
			continue
		}
		// Edited here too. Fine if GitHub now has exactly our file (e.g. our pull request
		// was merged) or exactly what we sent (merged, and edited again since).
		same, err := r.sameAs(remoteTree, p)
		if err != nil {
			return err
		}
		if !same && sent != nil {
			if same, err = sameEntry(sent, remoteTree, p); err != nil {
				return err
			}
		}
		if !same {
			conflicts = append(conflicts, p)
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return &ConflictError{Files: conflicts}
	}

	for _, p := range take {
		if err := r.restore(remoteTree, p); err != nil {
			return err
		}
	}
	// Move main and the index to GitHub's commit; files on disk are already right.
	wt, err := r.repo.Worktree()
	if err != nil {
		return err
	}
	if err := wt.Reset(&git.ResetOptions{Commit: remoteCommit.Hash, Mode: git.MixedReset}); err != nil {
		return fmt.Errorf("git reset: %w", err)
	}
	slog.Info("publish: pulled", "from", headCommit.Hash.String()[:12], "to", remoteCommit.Hash.String()[:12], "files", len(take))
	return nil
}

// commitAndPush commits the changes on top of main, points the local publish branch at that
// commit and force-pushes it, then puts main and the index back. The files stay as they are.
// Returns false (and pushes nothing) when the branch already holds exactly this commit's content.
func (r *Repo) commitAndPush(ctx context.Context, changes []Change) (bool, error) {
	wt, err := r.repo.Worktree()
	if err != nil {
		return false, err
	}
	head, err := r.repo.Head()
	if err != nil {
		return false, err
	}
	for _, c := range changes {
		if _, err := wt.Add(c.Path); err != nil { // a deleted file is removed from the index
			return false, fmt.Errorf("git add %s: %w", c.Path, err)
		}
	}
	title, body := describe(changes)
	sig := &object.Signature{Name: r.cfg.AuthorName, Email: r.cfg.AuthorEmail, When: time.Now()}
	hash, err := wt.Commit(title+"\n\n"+body, &git.CommitOptions{Author: sig, Committer: sig})
	// Whatever happened, main goes back to GitHub's commit: local edits are never committed to main.
	if resetErr := wt.Reset(&git.ResetOptions{Commit: head.Hash(), Mode: git.MixedReset}); resetErr != nil {
		return false, errors.Join(err, fmt.Errorf("git reset: %w", resetErr))
	}
	if err != nil {
		return false, fmt.Errorf("git commit: %w", err)
	}

	branch := plumbing.NewBranchReferenceName(r.cfg.Branch)
	if old, err := r.repo.Reference(branch, true); err == nil && r.sameCommitContent(old.Hash(), hash) {
		return false, nil // a second click: the pull request already has this
	}
	previous, _ := r.repo.Reference(branch, true)
	if err := r.repo.Storer.SetReference(plumbing.NewHashReference(branch, hash)); err != nil {
		return false, err
	}
	err = r.repo.PushContext(ctx, &git.PushOptions{
		RemoteName: "origin",
		// "+": replace the branch; it only ever holds the latest publish.
		RefSpecs: []config.RefSpec{config.RefSpec("+" + branch.String() + ":" + branch.String())},
		Auth:     r.auth(),
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		// The local branch must keep meaning "what GitHub has".
		if previous != nil {
			_ = r.repo.Storer.SetReference(previous)
		} else {
			_ = r.repo.Storer.RemoveReference(branch)
		}
		return false, fmt.Errorf("git push: %w", err)
	}
	return true, nil
}

// sameCommitContent reports whether two commits have the same parent and the same tree.
func (r *Repo) sameCommitContent(a, b plumbing.Hash) bool {
	ca, err1 := r.repo.CommitObject(a)
	cb, err2 := r.repo.CommitObject(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return ca.TreeHash == cb.TreeHash && slices.Equal(ca.ParentHashes, cb.ParentHashes)
}

// headTree returns HEAD's commit and tree.
func (r *Repo) headTree() (*object.Tree, *object.Commit, error) {
	head, err := r.repo.Head()
	if err != nil {
		return nil, nil, err
	}
	c, err := r.repo.CommitObject(head.Hash())
	if err != nil {
		return nil, nil, err
	}
	t, err := c.Tree()
	return t, c, err
}

// sentTree is the tree of the last pushed publish commit, or nil if there is none.
func (r *Repo) sentTree() (*object.Tree, error) {
	ref, err := r.repo.Reference(plumbing.NewBranchReferenceName(r.cfg.Branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := r.repo.CommitObject(ref.Hash())
	if err != nil {
		return nil, err
	}
	return c.Tree()
}

// sameAs reports whether the file on disk matches tree's version (both missing counts as the same).
func (r *Repo) sameAs(tree *object.Tree, p string) (bool, error) {
	dst, err := r.diskPath(p)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(dst)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return false, err
	}
	f, err := tree.File(p)
	if errors.Is(err, object.ErrFileNotFound) {
		return missing, nil
	}
	if err != nil {
		return false, err
	}
	if missing {
		return false, nil
	}
	return plumbing.ComputeHash(plumbing.BlobObject, data) == f.Hash, nil
}

// sameEntry reports whether two trees have the same version of p (both missing counts).
func sameEntry(a, b *object.Tree, p string) (bool, error) {
	ea, errA := a.FindEntry(p)
	eb, errB := b.FindEntry(p)
	for _, err := range []error{errA, errB} {
		if err != nil && !errors.Is(err, object.ErrEntryNotFound) && !errors.Is(err, object.ErrDirectoryNotFound) {
			return false, err
		}
	}
	if ea == nil || eb == nil {
		return ea == nil && eb == nil, nil
	}
	return ea.Hash == eb.Hash, nil
}

// restore makes the file on disk match tree's version: written atomically, or removed.
func (r *Repo) restore(tree *object.Tree, p string) error {
	dst, err := r.diskPath(p)
	if err != nil {
		return err
	}
	f, err := tree.File(p)
	if errors.Is(err, object.ErrFileNotFound) {
		if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if f.Mode != filemode.Regular && f.Mode != filemode.Executable {
		return fmt.Errorf("%s: unsupported file mode %s", p, f.Mode)
	}
	rd, err := f.Reader()
	if err != nil {
		return err
	}
	defer func() { _ = rd.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	perm, _ := f.Mode.ToOSFileMode()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".pull-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if _, err := io.Copy(tmp, rd); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm.Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst) // readers see the old or the new file, never half
}

// diskPath turns a repo path into a path inside the clone. Callers pass paths from a tree or
// from the status, which go-git already checked; IsLocal is a last guard against "../".
func (r *Repo) diskPath(p string) (string, error) {
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return "", fmt.Errorf("%q is not a path inside the repository", p)
	}
	return filepath.Join(r.cfg.Dir, filepath.FromSlash(p)), nil
}
