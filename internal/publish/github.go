package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// describe makes the commit and pull request text. The title is the squash commit's subject
// on main, so it follows the repo's convention: "content: <what changed>".
func describe(changes []Change) (title, body string) {
	verbs := map[string]string{Added: "add", Modified: "update", Deleted: "delete"}
	var parts []string
	var b strings.Builder
	b.WriteString("Published from the GameHungry admin.\n\n")
	for _, c := range changes {
		name := strings.TrimSuffix(path.Base(c.Path), ".md")
		parts = append(parts, verbs[c.Kind]+" "+name)
		fmt.Fprintf(&b, "- %s `%s`\n", c.Kind, c.Path)
	}
	title = "content: " + strings.Join(parts, ", ")
	if len(parts) > 3 || len(title) > 72 {
		title = fmt.Sprintf("content: publish %d changes", len(changes))
	}
	b.WriteString("\nJenkins checks this pull request; with auto-merge on, GitHub squash-merges it " +
		"when the checks pass and the main build deploys the site.\n")
	return title, b.String()
}

// ensurePullRequest finds the open pull request of the publish branch and updates its text,
// or opens one.
func (r *Repo) ensurePullRequest(ctx context.Context, title, body string) (*PullRequest, error) {
	owner, _, _ := strings.Cut(r.cfg.GitHubRepo, "/")
	q := url.Values{"state": {"open"}, "head": {owner + ":" + r.cfg.Branch}, "base": {r.cfg.Base}}
	var open []PullRequest
	if err := r.api(ctx, http.MethodGet, "/repos/"+r.cfg.GitHubRepo+"/pulls?"+q.Encode(), nil, &open); err != nil {
		return nil, err
	}
	fields := map[string]string{"title": title, "body": body}
	var pr PullRequest
	if len(open) > 0 {
		err := r.api(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/pulls/%d", r.cfg.GitHubRepo, open[0].Number), fields, &pr)
		return &pr, err
	}
	fields["head"], fields["base"] = r.cfg.Branch, r.cfg.Base
	err := r.api(ctx, http.MethodPost, "/repos/"+r.cfg.GitHubRepo+"/pulls", fields, &pr)
	return &pr, err
}

// enableAutoMerge asks GitHub to squash-merge the pull request once the required checks pass.
// Only GraphQL has this. It fails when the repo setting "Allow auto-merge" is off.
func (r *Repo) enableAutoMerge(ctx context.Context, pr *PullRequest) error {
	req := map[string]any{
		"query": `mutation($id: ID!) {
  enablePullRequestAutoMerge(input: {pullRequestId: $id, mergeMethod: SQUASH}) { clientMutationId }
}`,
		"variables": map[string]string{"id": pr.NodeID},
	}
	var resp struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := r.api(ctx, http.MethodPost, "/graphql", req, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return errors.New(resp.Errors[0].Message) // GraphQL reports errors with 200 OK
	}
	return nil
}

// api calls the GitHub API with the token and decodes the JSON answer into out.
func (r *Repo) api(ctx context.Context, method, endpoint string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(r.cfg.APIURL, "/")+endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+r.cfg.Token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.cfg.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		// GitHub's error JSON has a "message"; show it, not the whole body.
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		return fmt.Errorf("GitHub API %s %s: %s: %s", method, endpoint, resp.Status, e.Message)
	}
	return json.Unmarshal(data, out)
}
