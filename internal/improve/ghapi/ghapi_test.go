package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testToken is the token the tests' Clients send. No error may hold it.
const testToken = "ghp_testTokenThatNoErrorMayHold0123456789"

// openPull is pull request #42 as GitHub answers a request to read it:
// open, with two labels and a null merged_at, and with much that the
// package does not read.
const openPull = `{
  "url": "https://api.github.com/repos/gnosh-ai/gnosh/pulls/42",
  "id": 2716471234,
  "node_id": "PR_kwDOMrX0bM6h6Xyz",
  "html_url": "https://github.com/gnosh-ai/gnosh/pull/42",
  "diff_url": "https://github.com/gnosh-ai/gnosh/pull/42.diff",
  "issue_url": "https://api.github.com/repos/gnosh-ai/gnosh/issues/42",
  "number": 42,
  "state": "open",
  "locked": false,
  "title": "The pace check names the work it serves",
  "user": {"login": "gnosh-improve-bot", "id": 1234567, "type": "User", "site_admin": false},
  "body": "Every prompt names the work it serves.\n\nTested with go test ./internal/agent/ on the devbox.",
  "labels": [
    {"id": 7, "node_id": "LA_kwDOAAAAAA7", "url": "https://api.github.com/repos/gnosh-ai/gnosh/labels/gnosh-improve", "name": "gnosh-improve", "color": "0e8a16", "default": false, "description": "Opened by gnosh's work on itself"},
    {"id": 8, "node_id": "LA_kwDOAAAAAA8", "url": "https://api.github.com/repos/gnosh-ai/gnosh/labels/needs-review", "name": "needs-review", "color": "fbca04", "default": false, "description": null}
  ],
  "milestone": null,
  "active_lock_reason": null,
  "created_at": "2026-12-13T09:15:02Z",
  "updated_at": "2026-12-13T09:16:40Z",
  "closed_at": null,
  "merged_at": null,
  "merge_commit_sha": "e5bd3914e2e596debea16f433f57875b5b90bcd6",
  "assignee": null,
  "assignees": [],
  "requested_reviewers": [],
  "requested_teams": [],
  "head": {
    "label": "gnosh-ai:improve/pace-check",
    "ref": "improve/pace-check",
    "sha": "6dcb09b5b57875f334f61aebed695e2e4193db5e",
    "user": {"login": "gnosh-ai", "id": 99, "type": "Organization"},
    "repo": {"id": 1300192, "name": "gnosh", "full_name": "gnosh-ai/gnosh", "private": false}
  },
  "base": {
    "label": "gnosh-ai:main",
    "ref": "main",
    "sha": "0c1157f9b7d3b1a2c4e5f60718293a4b5c6d7e8f",
    "user": {"login": "gnosh-ai", "id": 99, "type": "Organization"},
    "repo": {"id": 1300192, "name": "gnosh", "full_name": "gnosh-ai/gnosh", "private": false}
  },
  "author_association": "MEMBER",
  "auto_merge": null,
  "draft": false,
  "merged": false,
  "mergeable": true,
  "rebaseable": true,
  "mergeable_state": "clean",
  "merged_by": null,
  "comments": 1,
  "review_comments": 0,
  "maintainer_can_modify": false,
  "commits": 3,
  "additions": 120,
  "deletions": 14,
  "changed_files": 5
}`

// wantOpen is openPull as a Pull.
var wantOpen = Pull{
	Number:         42,
	Title:          "The pace check names the work it serves",
	Body:           "Every prompt names the work it serves.\n\nTested with go test ./internal/agent/ on the devbox.",
	State:          "open",
	HeadRef:        "improve/pace-check",
	HeadSHA:        "6dcb09b5b57875f334f61aebed695e2e4193db5e",
	BaseRef:        "main",
	HTMLURL:        "https://github.com/gnosh-ai/gnosh/pull/42",
	Labels:         []string{"gnosh-improve", "needs-review"},
	Author:         "gnosh-improve-bot",
	MergeCommitSHA: "e5bd3914e2e596debea16f433f57875b5b90bcd6",
	CreatedAt:      time.Date(2026, 12, 13, 9, 15, 2, 0, time.UTC),
}

// mergedPull is pull request #41 as GitHub answers a request to read it:
// merged, with no labels and no description.
const mergedPull = `{
  "number": 41,
  "state": "closed",
  "title": "A tall question lifts the conversation and puts it back",
  "user": {"login": "gnosh-improve-bot", "id": 1234567, "type": "User"},
  "body": null,
  "labels": [],
  "created_at": "2026-12-12T22:40:10Z",
  "updated_at": "2026-12-13T11:02:34Z",
  "closed_at": "2026-12-13T11:02:33Z",
  "merged_at": "2026-12-13T11:02:33Z",
  "merge_commit_sha": "9a3f1c2d4e5b6a7980c1d2e3f4a5b6c7d8e9f0a1",
  "head": {"label": "gnosh-ai:improve/tall-question", "ref": "improve/tall-question", "sha": "accad42f00b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5"},
  "base": {"label": "gnosh-ai:main", "ref": "main", "sha": "6a793b6e7f8091a2b3c4d5e6f708192a3b4c5d6e"},
  "html_url": "https://github.com/gnosh-ai/gnosh/pull/41",
  "draft": false,
  "merged": true,
  "mergeable": null,
  "merged_by": {"login": "gnosh-merger", "id": 7778, "type": "User"}
}`

// request is one request the stand-in for GitHub was sent.
type request struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   string
}

// fakeGitHub stands in for api.github.com. It keeps every request it is
// sent, and answers each with the handler it was made with.
type fakeGitHub struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []request
}

func newFakeGitHub(t *testing.T, answer http.HandlerFunc) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.seen = append(g.seen, request{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Header: r.Header.Clone(), Body: string(body)})
		g.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

// client is a Client of the stand-in, about gnosh-ai/gnosh.
func (g *fakeGitHub) client() *Client {
	return &Client{BaseURL: g.srv.URL, Token: testToken, Repo: "gnosh-ai/gnosh"}
}

// requests is what the stand-in has been sent so far.
func (g *fakeGitHub) requests() []request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]request(nil), g.seen...)
}

// only is the one request the stand-in has been sent.
func (g *fakeGitHub) only(t *testing.T) request {
	t.Helper()
	seen := g.requests()
	require.Len(t, seen, 1)
	return seen[0]
}

// reply answers every request with status and body, as GitHub answers:
// in JSON.
func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// requireHeaders checks that r carries the headers GitHub wants on every
// request, and a Content-Type when it has a body.
func requireHeaders(t *testing.T, r request, withBody bool) {
	t.Helper()
	require.Equal(t, "Bearer "+testToken, r.Header.Get("Authorization"))
	require.Equal(t, "application/vnd.github+json", r.Header.Get("Accept"))
	require.Equal(t, "2022-11-28", r.Header.Get("X-GitHub-Api-Version"))
	require.Equal(t, "gnosh-improve", r.Header.Get("User-Agent"))
	if withBody {
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
	} else {
		require.Empty(t, r.Header.Get("Content-Type"))
		require.Empty(t, r.Body)
	}
}

// requireRequest checks that r is method to path, with no query, with the
// headers GitHub wants, and with body as its JSON ("" for no body).
func requireRequest(t *testing.T, r request, method, path, body string) {
	t.Helper()
	require.Equal(t, method, r.Method)
	require.Equal(t, path, r.Path)
	require.Empty(t, r.Query)
	requireHeaders(t, r, body != "")
	if body != "" {
		require.JSONEq(t, body, r.Body)
	}
}

// requireNoToken checks that err is an error that does not give the token
// away.
func requireNoToken(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	require.NotContains(t, err.Error(), testToken)
}

// listed is a pull request as GitHub's list of them has one, which leaves
// out the merged field: merged when mergedAt is not "".
func listed(number int, mergedAt string, labels ...string) string {
	tags := []map[string]any{}
	for _, l := range labels {
		tags = append(tags, map[string]any{"name": l, "color": "ededed", "default": false})
	}
	p := map[string]any{
		"number": number, "state": "open", "title": fmt.Sprintf("Change %d", number), "draft": false,
		"user": map[string]any{"login": "gnosh-improve-bot"}, "labels": tags, "merged_at": nil,
		"head": map[string]any{"ref": fmt.Sprintf("improve/change-%d", number), "sha": fmt.Sprintf("%040x", number)},
		"base": map[string]any{"ref": "main"},
	}
	if mergedAt != "" {
		p["state"], p["merged_at"] = "closed", mergedAt
	}
	data, _ := json.Marshal(p) // Maps of plain values always marshal.
	return string(data)
}

// pageOf is a page of GitHub's list of pull requests.
func pageOf(pulls ...string) string { return "[" + strings.Join(pulls, ",") + "]" }

// numbers is the numbers of pulls, in order.
func numbers(pulls []Pull) []int {
	var ns []int
	for _, p := range pulls {
		ns = append(ns, p.Number)
	}
	return ns
}

// roundTrip is an http.RoundTripper made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCreatePull(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, reply(http.StatusCreated, openPull))
	got, err := g.client().CreatePull(t.Context(), NewPull{
		Title: "The pace check names the work it serves",
		Body:  "Every prompt names the work it serves.",
		Head:  "improve/pace-check",
		Base:  "main",
		Draft: true,
	})
	require.NoError(t, err)
	require.Equal(t, wantOpen, got)
	requireRequest(t, g.only(t), http.MethodPost, "/repos/gnosh-ai/gnosh/pulls",
		`{"title":"The pace check names the work it serves","body":"Every prompt names the work it serves.","head":"improve/pace-check","base":"main","draft":true}`)
}

// GetPull reads a pull request from GitHub's own JSON: the fields under
// head, base, labels and user, a null body as "", and a null merged_at as
// the zero time.
func TestGetPull(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/gnosh-ai/gnosh/pulls/41" {
			reply(http.StatusOK, mergedPull)(w, r)
			return
		}
		reply(http.StatusOK, openPull)(w, r)
	})
	got, err := g.client().GetPull(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, wantOpen, got)
	require.True(t, got.MergedAt.IsZero())
	requireRequest(t, g.only(t), http.MethodGet, "/repos/gnosh-ai/gnosh/pulls/42", "")

	got, err = g.client().GetPull(t.Context(), 41)
	require.NoError(t, err)
	require.Equal(t, Pull{
		Number:         41,
		Title:          "A tall question lifts the conversation and puts it back",
		State:          "closed",
		Merged:         true,
		HeadRef:        "improve/tall-question",
		HeadSHA:        "accad42f00b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5",
		BaseRef:        "main",
		HTMLURL:        "https://github.com/gnosh-ai/gnosh/pull/41",
		Author:         "gnosh-improve-bot",
		MergeCommitSHA: "9a3f1c2d4e5b6a7980c1d2e3f4a5b6c7d8e9f0a1",
		CreatedAt:      time.Date(2026, 12, 12, 22, 40, 10, 0, time.UTC),
		MergedAt:       time.Date(2026, 12, 13, 11, 2, 33, 0, time.UTC),
	}, got)
}

// AddLabels, Comment and ClosePull send what GitHub's API asks for, where
// it asks for it, and take any 2xx as done.
func TestCallsThatAnswerNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		call         func(context.Context, *Client) error
		status       int
		method, path string
		body         string
	}{
		{
			name: "AddLabels",
			call: func(ctx context.Context, c *Client) error {
				return c.AddLabels(ctx, 42, "gnosh-improve", "needs-review")
			},
			status: http.StatusOK, method: http.MethodPost, path: "/repos/gnosh-ai/gnosh/issues/42/labels",
			body: `{"labels":["gnosh-improve","needs-review"]}`,
		},
		{
			name:   "Comment",
			call:   func(ctx context.Context, c *Client) error { return c.Comment(ctx, 42, "The tests pass on the devbox.") },
			status: http.StatusCreated, method: http.MethodPost, path: "/repos/gnosh-ai/gnosh/issues/42/comments",
			body: `{"body":"The tests pass on the devbox."}`,
		},
		{
			name:   "ClosePull",
			call:   func(ctx context.Context, c *Client) error { return c.ClosePull(ctx, 42) },
			status: http.StatusOK, method: http.MethodPatch, path: "/repos/gnosh-ai/gnosh/pulls/42",
			body: `{"state":"closed"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newFakeGitHub(t, reply(tc.status, `{"id":1}`))
			require.NoError(t, tc.call(t.Context(), g.client()))
			requireRequest(t, g.only(t), tc.method, tc.path, tc.body)
		})
	}

	// Adding no labels sends nothing.
	g := newFakeGitHub(t, reply(http.StatusOK, `[]`))
	require.NoError(t, g.client().AddLabels(t.Context(), 42))
	require.Empty(t, g.requests())
}

// ListPulls asks for 100 pull requests a page, follows GitHub's Link
// header to the next page, and keeps the pull requests that carry the
// label, in any case. GitHub's list leaves out the merged field, so a
// merged_at says it.
func TestListPulls(t *testing.T) {
	t.Parallel()
	first := pageOf(listed(41, "", "gnosh-improve"), listed(40, "", "other"))
	second := pageOf(listed(39, "", "Gnosh-Improve", "other"), listed(38, "2026-12-12T08:00:00Z", "gnosh-improve"))
	g := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		at := "http://" + r.Host + "/repositories/1300192/pulls?per_page=100&state=all&page="
		switch r.URL.Path {
		case "/repos/gnosh-ai/gnosh/pulls":
			w.Header().Set("Link", `<`+at+`2>; rel="next", <`+at+`2>; rel="last"`)
			reply(http.StatusOK, first)(w, r)
		case "/repositories/1300192/pulls":
			w.Header().Set("Link", `<`+at+`1>; rel="prev", <`+at+`1>; rel="first"`)
			reply(http.StatusOK, second)(w, r)
		default:
			reply(http.StatusNotFound, `{"message":"Not Found"}`)(w, r)
		}
	})
	c := g.client()

	pulls, err := c.ListPulls(t.Context(), "all", "gnosh-improve")
	require.NoError(t, err)
	require.Equal(t, []int{41, 39, 38}, numbers(pulls))
	require.False(t, pulls[0].Merged)
	require.Equal(t, "improve/change-41", pulls[0].HeadRef)
	require.Equal(t, []string{"Gnosh-Improve", "other"}, pulls[1].Labels)
	require.True(t, pulls[2].Merged)
	require.Equal(t, time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC), pulls[2].MergedAt)
	seen := g.requests()
	require.Len(t, seen, 2)
	require.Equal(t, "/repos/gnosh-ai/gnosh/pulls", seen[0].Path)
	require.Equal(t, url.Values{"state": {"all"}, "per_page": {"100"}}, seen[0].Query)
	require.Equal(t, "/repositories/1300192/pulls", seen[1].Path)
	require.Equal(t, url.Values{"state": {"all"}, "per_page": {"100"}, "page": {"2"}}, seen[1].Query)
	for _, r := range seen {
		require.Equal(t, http.MethodGet, r.Method)
		requireHeaders(t, r, false)
	}

	// With no label every pull request is kept, and with no state GitHub's
	// own is left to it.
	pulls, err = c.ListPulls(t.Context(), "", "")
	require.NoError(t, err)
	require.Equal(t, []int{41, 40, 39, 38}, numbers(pulls))
	require.Equal(t, url.Values{"per_page": {"100"}}, g.requests()[2].Query)
}

// ListPulls reads ten pages at most, however many more GitHub says there
// are.
func TestListPullsStopsAfterTenPages(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			n = 1
		}
		w.Header().Set("Link", fmt.Sprintf(`<http://%s/repositories/1300192/pulls?per_page=100&page=%d>; rel="next"`, r.Host, n+1))
		reply(http.StatusOK, pageOf(listed(n, "")))(w, r)
	})
	pulls, err := g.client().ListPulls(t.Context(), "open", "")
	require.NoError(t, err)
	require.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, numbers(pulls))
	require.Len(t, g.requests(), 10)
}

// A Link to a next page on another host is not followed, so the token goes
// nowhere but to GitHub.
func TestListPullsStaysOnGitHub(t *testing.T) {
	t.Parallel()
	elsewhere := newFakeGitHub(t, reply(http.StatusOK, `[]`))
	g := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `<`+elsewhere.srv.URL+`/repositories/1300192/pulls?page=2>; rel="next"`)
		reply(http.StatusOK, pageOf(listed(41, "")))(w, r)
	})
	_, err := g.client().ListPulls(t.Context(), "open", "")
	require.ErrorContains(t, err, "not followed")
	requireNoToken(t, err)
	require.Len(t, g.requests(), 1)
	require.Empty(t, elsewhere.requests())
}

// MergePull squashes, holds GitHub to the head commit that was reviewed,
// and reads GitHub's answer.
func TestMergePull(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, reply(http.StatusOK, `{"sha":"9a3f1c2d4e5b6a7980c1d2e3f4a5b6c7d8e9f0a1","merged":true,"message":"Pull Request successfully merged"}`))
	c := g.client()
	got, err := c.MergePull(t.Context(), 42, "6dcb09b5b57875f334f61aebed695e2e4193db5e",
		"The pace check names the work it serves (#42)", "Every prompt names the work it serves.")
	require.NoError(t, err)
	require.Equal(t, MergeResult{SHA: "9a3f1c2d4e5b6a7980c1d2e3f4a5b6c7d8e9f0a1", Merged: true, Message: "Pull Request successfully merged"}, got)
	requireRequest(t, g.only(t), http.MethodPut, "/repos/gnosh-ai/gnosh/pulls/42/merge",
		`{"sha":"6dcb09b5b57875f334f61aebed695e2e4193db5e","merge_method":"squash","commit_title":"The pace check names the work it serves (#42)","commit_message":"Every prompt names the work it serves."}`)

	// With no title or message, GitHub's own are left to it.
	_, err = c.MergePull(t.Context(), 42, "6dcb09b5b57875f334f61aebed695e2e4193db5e", "", "")
	require.NoError(t, err)
	require.JSONEq(t, `{"sha":"6dcb09b5b57875f334f61aebed695e2e4193db5e","merge_method":"squash"}`, g.requests()[1].Body)
}

// A branch that moved on after it was reviewed is not merged: GitHub
// answers 409, and MergePull returns that as an *APIError. With no head
// commit to hold GitHub to, nothing is sent.
func TestMergePullBranchMoved(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, reply(http.StatusConflict, `{"message":"Head branch was modified. Review and try the merge again.","documentation_url":"https://docs.github.com/rest/pulls/pulls#merge-a-pull-request","status":"409"}`))
	_, err := g.client().MergePull(t.Context(), 42, "6dcb09b5b57875f334f61aebed695e2e4193db5e", "A title", "A message")
	require.IsType(t, &APIError{}, err)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, &APIError{
		Method:  http.MethodPut,
		Path:    "/repos/gnosh-ai/gnosh/pulls/42/merge",
		Status:  http.StatusConflict,
		Message: "Head branch was modified. Review and try the merge again.",
	}, apiErr)
	require.Equal(t, "GitHub answered PUT /repos/gnosh-ai/gnosh/pulls/42/merge with 409 Conflict: Head branch was modified. Review and try the merge again.", err.Error())
	requireNoToken(t, err)

	_, err = g.client().MergePull(t.Context(), 42, "", "A title", "A message")
	require.ErrorContains(t, err, "head commit")
	require.Len(t, g.requests(), 1)
}

// An answer outside 2xx is an *APIError whose message is GitHub's, with
// its reasons for a request it found invalid, or else the start of what
// came back; and it never holds the token.
func TestAPIErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name: "a message", status: http.StatusNotFound,
			body: `{"message":"Not Found","documentation_url":"https://docs.github.com/rest/pulls/pulls#get-a-pull-request","status":"404"}`,
			want: "Not Found",
		},
		{
			name: "the reasons for an invalid request", status: http.StatusUnprocessableEntity,
			body: `{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"A pull request already exists for gnosh-ai:improve/pace-check."},` +
				`{"resource":"PullRequest","field":"base","code":"invalid"},"No commits between main and improve/pace-check"],"status":"422"}`,
			want: "Validation Failed (A pull request already exists for gnosh-ai:improve/pace-check.; PullRequest base invalid; No commits between main and improve/pace-check)",
		},
		{
			name: "a page that is not JSON", status: http.StatusBadGateway,
			body: "<html>" + strings.Repeat("x", 400) + "</html>",
			want: "<html>" + strings.Repeat("x", 294),
		},
		{
			name: "a character cut at 300 bytes", status: http.StatusInternalServerError,
			body: "x" + strings.Repeat("é", 200),
			want: "x" + strings.Repeat("é", 149),
		},
		{
			name: "an answer that quotes the token", status: http.StatusUnauthorized,
			body: `{"message":"Bad credentials: Bearer ` + testToken + `"}`,
			want: "Bad credentials: Bearer [token]",
		},
		{name: "no answer at all", status: http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newFakeGitHub(t, reply(tc.status, tc.body))
			_, err := g.client().GetPull(t.Context(), 42)
			var apiErr *APIError
			require.ErrorAs(t, err, &apiErr)
			require.Equal(t, tc.status, apiErr.Status)
			require.Equal(t, tc.want, apiErr.Message)
			require.Contains(t, err.Error(), "GitHub answered GET /repos/gnosh-ai/gnosh/pulls/42 with "+strconv.Itoa(tc.status)+" "+http.StatusText(tc.status))
			requireNoToken(t, err)
		})
	}
}

// A Client whose Repo is not owner/name, or that has no token, sends
// nothing, whatever it is asked.
func TestRefusedBeforeSending(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	calls := map[string]func(*Client) error{
		"CreatePull": func(c *Client) error {
			_, err := c.CreatePull(ctx, NewPull{Title: "A title", Head: "improve/x", Base: "main"})
			return err
		},
		"AddLabels": func(c *Client) error { return c.AddLabels(ctx, 42, "gnosh-improve") },
		"ListPulls": func(c *Client) error { _, err := c.ListPulls(ctx, "open", ""); return err },
		"GetPull":   func(c *Client) error { _, err := c.GetPull(ctx, 42); return err },
		"MergePull": func(c *Client) error {
			_, err := c.MergePull(ctx, 42, "6dcb09b5b57875f334f61aebed695e2e4193db5e", "A title", "A message")
			return err
		},
		"Comment":   func(c *Client) error { return c.Comment(ctx, 42, "A comment") },
		"ClosePull": func(c *Client) error { return c.ClosePull(ctx, 42) },
	}
	g := newFakeGitHub(t, reply(http.StatusOK, `{}`))
	for _, repo := range []string{"", "gnosh", "gnosh-ai/", "/gnosh", "gnosh-ai/gnosh/pulls", "gnosh-ai/gnosh?state=all", "gnosh ai/gnosh", "gnosh-ai/.."} {
		for name, call := range calls {
			c := g.client()
			c.Repo = repo
			require.ErrorContains(t, call(c), "not of the form owner/name", "%s with the Repo %q", name, repo)
		}
	}
	for name, call := range calls {
		c := g.client()
		c.Token = ""
		require.ErrorContains(t, call(c), "has no token", name)
	}
	require.Empty(t, g.requests())
}

// A Client with only a Token and a Repo calls api.github.com as
// "gnosh-improve"; a BaseURL, a UserAgent and an HTTP client of its own
// take their places.
func TestDefaults(t *testing.T) {
	t.Parallel()
	var asked []string
	answer := roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.String()+" as "+r.Header.Get("User-Agent"))
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(openPull)), Request: r}, nil
	})
	c := &Client{Token: testToken, Repo: "gnosh-ai/gnosh", HTTP: &http.Client{Transport: answer}}
	_, err := c.GetPull(t.Context(), 42)
	require.NoError(t, err)
	c.BaseURL, c.UserAgent = "https://ghe.example.com/api/v3/", "gnosh-improve-test"
	_, err = c.GetPull(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, []string{
		"https://api.github.com/repos/gnosh-ai/gnosh/pulls/42 as gnosh-improve",
		"https://ghe.example.com/api/v3/repos/gnosh-ai/gnosh/pulls/42 as gnosh-improve-test",
	}, asked)
	require.Equal(t, 30*time.Second, defaultHTTP.Timeout)
}

// An answer longer than bodyMost is not read.
func TestAnswerTooLong(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t, reply(http.StatusOK, strings.Repeat(" ", bodyMost)+openPull))
	_, err := g.client().GetPull(t.Context(), 42)
	require.ErrorContains(t, err, "longer than")
	requireNoToken(t, err)
}

// A GitHub that cannot be reached, and a request whose context is done,
// are errors that say so and give nothing away.
func TestNotAnswered(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	_, err := (&Client{BaseURL: gone.URL, Token: testToken, Repo: "gnosh-ai/gnosh"}).GetPull(t.Context(), 42)
	require.ErrorContains(t, err, "GitHub did not answer")
	requireNoToken(t, err)

	g := newFakeGitHub(t, reply(http.StatusOK, openPull))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = g.client().GetPull(ctx, 42)
	require.ErrorIs(t, err, context.Canceled)
	requireNoToken(t, err)
	require.Empty(t, g.requests())
}

// LoadToken takes GH_TOKEN, then GITHUB_TOKEN, then the file, and says
// where it looked when none holds a token.
func TestLoadToken(t *testing.T) {
	env := map[string]string{}
	getenv := func(name string) string { return env[name] }
	dir := t.TempDir()
	file := filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(file, []byte("  ghp_fromTheFile\n"), 0o600))

	token, err := LoadToken(getenv, file)
	require.NoError(t, err)
	require.Equal(t, "ghp_fromTheFile", token)
	env["GITHUB_TOKEN"] = "ghp_fromGITHUB_TOKEN\n"
	token, err = LoadToken(getenv, file)
	require.NoError(t, err)
	require.Equal(t, "ghp_fromGITHUB_TOKEN", token)
	env["GH_TOKEN"] = "ghp_fromGH_TOKEN"
	token, err = LoadToken(getenv, file)
	require.NoError(t, err)
	require.Equal(t, "ghp_fromGH_TOKEN", token)

	// With none, the error says where LoadToken looked.
	clear(env)
	env["GH_TOKEN"] = "  "
	_, err = LoadToken(getenv, "")
	require.ErrorContains(t, err, "no GH_TOKEN or GITHUB_TOKEN")
	require.ErrorContains(t, err, "no token file was named")
	missing := filepath.Join(dir, "missing")
	_, err = LoadToken(getenv, missing)
	require.ErrorContains(t, err, "no GH_TOKEN or GITHUB_TOKEN")
	require.ErrorContains(t, err, "there is no file "+missing)
	empty := filepath.Join(dir, "empty")
	require.NoError(t, os.WriteFile(empty, []byte(" \n"), 0o600))
	_, err = LoadToken(getenv, empty)
	require.ErrorContains(t, err, empty+" is empty")
	// A file that cannot be read is an error of its own, which names it.
	_, err = LoadToken(getenv, dir)
	require.ErrorContains(t, err, "could not be read")
	require.ErrorContains(t, err, dir)

	// With no getenv, the process's environment is read.
	t.Setenv("GH_TOKEN", "ghp_fromTheProcess")
	token, err = LoadToken(nil, "")
	require.NoError(t, err)
	require.Equal(t, "ghp_fromTheProcess", token)
}
