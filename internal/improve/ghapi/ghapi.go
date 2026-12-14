// Package ghapi is a small client of GitHub's REST API, for the background
// job that opens pull requests on gnosh's repository and, on one machine,
// merges them. It makes the few calls that job needs (open a pull request,
// label it, list and read pull requests, comment on one, merge one, close
// one), with nothing but the standard library.
//
// A Client is about one repository, its Repo, and sends its Token with
// every request. An answer outside 2xx is an *APIError with GitHub's status
// and message, so the job can tell a merge GitHub refused because the
// branch moved on after it was reviewed (409) from any other failure. No
// error the package returns holds the token.
package ghapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultBaseURL is where GitHub's REST API is.
	defaultBaseURL = "https://api.github.com"

	// defaultUserAgent names the job to GitHub, which refuses a request
	// that has no User-Agent.
	defaultUserAgent = "gnosh-improve"

	// apiVersion is the version of the REST API every request asks for,
	// which fixes the shape of GitHub's answers.
	apiVersion = "2022-11-28"

	// bodyMost is the most of an answer that is read. A page of 100 pull
	// requests takes a few megabytes, unless many of them have
	// descriptions near GitHub's limit of 65,536 characters.
	bodyMost = 16 << 20

	// excerptMost is how much of an answer that is not GitHub's JSON an
	// APIError keeps.
	excerptMost = 300

	// pagesMost is how many pages of 100 pull requests ListPulls reads.
	pagesMost = 10
)

// defaultHTTP sends the requests of a Client with no HTTP of its own. It
// gives up on a request, answer included, after 30 seconds.
var defaultHTTP = &http.Client{Timeout: 30 * time.Second}

// repoForm is the form of Client.Repo: an owner and a repository's name,
// in the characters GitHub allows in them.
var repoForm = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)

// Client calls GitHub's REST API about one repository. Token and Repo must
// be set; the other fields have defaults.
type Client struct {
	// BaseURL is the address of the API, "https://api.github.com" when
	// empty. A test points it at a stand-in.
	BaseURL string

	// Token is sent with every request, as a bearer token. A Client with
	// no Token sends nothing.
	Token string

	// Repo is the repository every call is about, as "owner/name". A
	// Client whose Repo is not of that form sends nothing.
	Repo string

	// HTTP sends the requests. When nil, a client that gives up on a
	// request after 30 seconds does.
	HTTP *http.Client

	// UserAgent names the caller to GitHub, "gnosh-improve" when empty.
	UserAgent string
}

// LoadToken finds the token a Client sends: the environment's GH_TOKEN,
// else its GITHUB_TOKEN (the order the gh command reads them in), else the
// contents of file when file is not "". Each is trimmed of spaces and line
// breaks. getenv reads the environment; it is os.Getenv when nil. When none
// of them holds a token, the error says where LoadToken looked. No error
// holds a token.
func LoadToken(getenv func(string) string, file string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(getenv(name)); token != "" {
			return token, nil
		}
	}
	const looked = "no GitHub token was found: the environment has no GH_TOKEN or GITHUB_TOKEN"
	if file == "" {
		return "", errors.New(looked + ", and no token file was named")
	}
	data, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%s, and there is no file %s", looked, file)
	case err != nil:
		return "", fmt.Errorf("the GitHub token file could not be read: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("%s, and %s is empty", looked, file)
	}
	return token, nil
}

// Pull is a pull request: as much of one as the job reads.
type Pull struct {
	// Number is the pull request's number in the repository, as in #42.
	Number int

	// Title and Body are what the pull request says of itself.
	Title string
	Body  string

	// State is "open" or "closed". A merged pull request is closed, and
	// Merged.
	State  string
	Merged bool

	// Draft is set while the pull request is a draft, which GitHub does
	// not merge.
	Draft bool

	// HeadRef is the branch the changes are on, and HeadSHA the commit at
	// its tip when GitHub answered. BaseRef is the branch they are to be
	// merged into.
	HeadRef string
	HeadSHA string
	BaseRef string

	// HTMLURL is the pull request's page on github.com.
	HTMLURL string

	// Labels are the names of the labels it carries.
	Labels []string

	// Author is the login of the account that opened it.
	Author string

	// MergeCommitSHA is the commit the merge made on the base branch.
	// Until the pull request is merged, GitHub fills it with a trial
	// merge's.
	MergeCommitSHA string

	// CreatedAt is when the pull request was opened, and MergedAt when it
	// was merged: the zero time while it is not.
	CreatedAt time.Time
	MergedAt  time.Time
}

// HasLabel reports whether the pull request carries the label name. Case
// does not count, as it does not in GitHub's label names.
func (p Pull) HasLabel(name string) bool {
	return slices.ContainsFunc(p.Labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// NewPull is a pull request to open.
type NewPull struct {
	// Title and Body are what it says of itself. Body is Markdown.
	Title string `json:"title"`
	Body  string `json:"body"`

	// Head is the branch the changes are on, pushed already, and Base the
	// branch they are to be merged into, such as "main".
	Head string `json:"head"`
	Base string `json:"base"`

	// Draft opens it as a draft.
	Draft bool `json:"draft"`
}

// MergeResult is GitHub's answer to a merge it made.
type MergeResult struct {
	// SHA is the commit the merge made on the base branch.
	SHA string `json:"sha"`

	// Merged is set when the pull request was merged.
	Merged bool `json:"merged"`

	// Message is GitHub's word on it, such as "Pull Request successfully
	// merged".
	Message string `json:"message"`
}

// APIError is an answer from GitHub outside 2xx: GitHub had the request,
// and refused it or failed at it.
type APIError struct {
	// Method and Path are the request's, such as "PUT" and
	// "/repos/gnosh-ai/gnosh/pulls/42/merge". Path keeps the query, if
	// there is one.
	Method string
	Path   string

	// Status is the HTTP status, such as 409.
	Status int

	// Message is GitHub's word on it: the "message" of its JSON, with the
	// reasons it gives for a request it found invalid, or else the start
	// of the answer, at most 300 bytes of it.
	Message string
}

// Error says what request GitHub refused, with what status, and why.
func (e *APIError) Error() string {
	status := strconv.Itoa(e.Status)
	if text := http.StatusText(e.Status); text != "" {
		status += " " + text
	}
	if e.Message == "" {
		return fmt.Sprintf("GitHub answered %s %s with %s", e.Method, e.Path, status)
	}
	return fmt.Sprintf("GitHub answered %s %s with %s: %s", e.Method, e.Path, status, e.Message)
}

// CreatePull opens a pull request and returns it as GitHub made it.
func (c *Client) CreatePull(ctx context.Context, p NewPull) (Pull, error) {
	var out pullJSON
	if err := c.call(ctx, http.MethodPost, "/pulls", p, &out); err != nil {
		return Pull{}, err
	}
	return out.pull(), nil
}

// AddLabels adds labels to the ones pull request number carries. GitHub
// keeps a pull request's labels on its issue, so the request goes there,
// and GitHub makes any label the repository does not have yet. With no
// labels, nothing is sent.
func (c *Client) AddLabels(ctx context.Context, number int, labels ...string) error {
	if len(labels) == 0 {
		return nil
	}
	return c.call(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/labels", number), map[string][]string{"labels": labels}, nil)
}

// ListPulls returns the repository's pull requests in state ("open",
// "closed" or "all"; GitHub takes "" for "open") that carry label, or all
// of them when label is "". It reads them 100 to a page, newest first,
// following GitHub's Link header from each page to the next, and stops
// after ten pages.
func (c *Client) ListPulls(ctx context.Context, state, label string) ([]Pull, error) {
	query := url.Values{"per_page": {"100"}}
	if state != "" {
		query.Set("state", state)
	}
	address, err := c.address("/pulls?" + query.Encode())
	if err != nil {
		return nil, err
	}
	var pulls []Pull
	for range pagesMost {
		var page []pullJSON
		header, err := c.send(ctx, http.MethodGet, address, nil, &page)
		if err != nil {
			return nil, err
		}
		for i := range page {
			if p := page[i].pull(); label == "" || p.HasLabel(label) {
				pulls = append(pulls, p)
			}
		}
		next, err := nextPage(address, header)
		if err != nil {
			return nil, err
		}
		if next == "" {
			break
		}
		address = next
	}
	return pulls, nil
}

// GetPull reads pull request number.
func (c *Client) GetPull(ctx context.Context, number int) (Pull, error) {
	var out pullJSON
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/pulls/%d", number), nil, &out); err != nil {
		return Pull{}, err
	}
	return out.pull(), nil
}

// MergePull squashes pull request number into its base branch as one
// commit, with title and message (GitHub's own for either when it is "").
// sha is the head commit that was reviewed, and it must be given: when the
// branch has moved on from it, GitHub refuses the merge, and MergePull
// returns an *APIError with Status 409. A pull request GitHub cannot merge
// as it stands, such as one with a conflict or a required check that has
// not passed, is refused with 405.
func (c *Client) MergePull(ctx context.Context, number int, sha, title, message string) (MergeResult, error) {
	if sha == "" {
		return MergeResult{}, fmt.Errorf("pull request #%d was not merged: no head commit was given to hold GitHub to", number)
	}
	in := struct {
		SHA     string `json:"sha"`
		Method  string `json:"merge_method"`
		Title   string `json:"commit_title,omitempty"`
		Message string `json:"commit_message,omitempty"`
	}{sha, "squash", title, message}
	var out MergeResult
	if err := c.call(ctx, http.MethodPut, fmt.Sprintf("/pulls/%d/merge", number), in, &out); err != nil {
		return MergeResult{}, err
	}
	return out, nil
}

// Comment adds body, in Markdown, to pull request number's conversation,
// which GitHub keeps on its issue.
func (c *Client) Comment(ctx context.Context, number int, body string) error {
	return c.call(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/comments", number), map[string]string{"body": body}, nil)
}

// ClosePull closes pull request number without merging it. Its branch is
// left as it is.
func (c *Client) ClosePull(ctx context.Context, number int) error {
	return c.call(ctx, http.MethodPatch, fmt.Sprintf("/pulls/%d", number), map[string]string{"state": "closed"}, nil)
}

// call sends one request about the repository, to path under
// /repos/owner/name; see send.
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	address, err := c.address(path)
	if err != nil {
		return err
	}
	_, err = c.send(ctx, method, address, in, out)
	return err
}

// address is the address of path under the repository, or an error when
// the Client is not fit to send anything: its Repo is not owner/name, or
// it has no Token.
func (c *Client) address(path string) (string, error) {
	if _, name, _ := strings.Cut(c.Repo, "/"); !repoForm.MatchString(c.Repo) || strings.Trim(name, ".") == "" {
		return "", fmt.Errorf("the GitHub repository %q is not of the form owner/name: nothing was sent", c.Repo)
	}
	if c.Token == "" {
		return "", fmt.Errorf("the GitHub client for %s has no token: nothing was sent", c.Repo)
	}
	return strings.TrimRight(cmp.Or(c.BaseURL, defaultBaseURL), "/") + "/repos/" + c.Repo + path, nil
}

// send sends one request to address, with in, when it is not nil, as its
// JSON body, and returns the answer's headers. A 2xx answer's JSON is
// decoded into out, when out is not nil; any other answer is an *APIError.
func (c *Client) send(ctx context.Context, method, address string, in, out any) (http.Header, error) {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("the body of %s %s could not be written as JSON: %w", method, address, err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, fmt.Errorf("%s %s cannot be sent: %w", method, address, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", cmp.Or(c.UserAgent, defaultUserAgent))
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cmp.Or(c.HTTP, defaultHTTP).Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub did not answer: %w", err)
	}
	defer resp.Body.Close()
	path := req.URL.RequestURI()
	data, err := io.ReadAll(io.LimitReader(resp.Body, bodyMost+1))
	if resp.StatusCode/100 != 2 {
		e := apiError(method, path, resp.StatusCode, data)
		// An answer that quotes the request, as a proxy's page may, does
		// not carry the token on into the error.
		if c.Token != "" {
			e.Message = strings.ReplaceAll(e.Message, c.Token, "[token]")
		}
		return nil, e
	}
	if out == nil {
		return resp.Header, nil
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("GitHub's answer to %s %s did not arrive whole: %w", method, path, err)
	case len(data) > bodyMost:
		return nil, fmt.Errorf("GitHub's answer to %s %s is longer than %d bytes, and is not read", method, path, bodyMost)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("GitHub's answer to %s %s is not the JSON expected: %w", method, path, err)
	}
	return resp.Header, nil
}

// apiError is the error for an answer to method at path with a status
// outside 2xx and the body data.
func apiError(method, path string, status int, data []byte) *APIError {
	e := &APIError{Method: method, Path: path, Status: status}
	var answer struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(data, &answer); err != nil || answer.Message == "" {
		e.Message = excerpt(data)
		return e
	}
	e.Message = answer.Message
	var reasons []string
	for _, raw := range answer.Errors {
		if r := reason(raw); r != "" {
			reasons = append(reasons, r)
		}
	}
	if len(reasons) > 0 {
		e.Message += " (" + strings.Join(reasons, "; ") + ")"
	}
	return e
}

// reason is one of the reasons GitHub gives for refusing a request as
// invalid, in words. Most are objects, with a message or with only a code
// for a resource's field; a few endpoints give a plain string.
func reason(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var r struct{ Resource, Field, Code, Message string }
	if json.Unmarshal(raw, &r) != nil {
		return ""
	}
	if r.Message != "" {
		return r.Message
	}
	return strings.Join(strings.Fields(r.Resource+" "+r.Field+" "+r.Code), " ")
}

// excerpt is the start of an answer that is not GitHub's JSON, such as a
// proxy's page: its first excerptMost bytes, with a character cut in two
// at the end left out.
func excerpt(data []byte) string {
	if len(data) > excerptMost {
		data = data[:excerptMost]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
}

// nextPage is the address of the page after the one at address, as the
// Link header in header names it, or "" after the last page. A next page
// on any host but address's is refused, so that the token goes nowhere
// else.
func nextPage(address string, header http.Header) (string, error) {
	link := nextLink(header.Get("Link"))
	if link == "" {
		return "", nil
	}
	here, err := url.Parse(address)
	if err != nil {
		return "", fmt.Errorf("%s is no address: %w", address, err)
	}
	next, err := here.Parse(link)
	if err != nil {
		return "", fmt.Errorf("GitHub's link to the next page of pull requests, %q, is no address: %w", link, err)
	}
	if next.Scheme != here.Scheme || next.Host != here.Host {
		return "", fmt.Errorf("GitHub's link to the next page of pull requests leads to %s://%s, not to %s://%s, and was not followed, so that the token goes nowhere else", next.Scheme, next.Host, here.Scheme, here.Host)
	}
	return next.String(), nil
}

// nextLink is the target of the link with rel="next" in a Link header, as
// GitHub writes one:
//
//	<https://api.github.com/repositories/1/pulls?page=2>; rel="next", <https://api.github.com/repositories/1/pulls?page=5>; rel="last"
//
// or "" when it has none.
func nextLink(header string) string {
	for _, link := range strings.Split(header, ",") {
		target, params, _ := strings.Cut(link, ";")
		target = strings.TrimSpace(target)
		if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			key, value, _ := strings.Cut(param, "=")
			rels := strings.Fields(strings.ToLower(strings.Trim(strings.TrimSpace(value), `"`)))
			if strings.EqualFold(strings.TrimSpace(key), "rel") && slices.Contains(rels, "next") {
				return target[1 : len(target)-1]
			}
		}
	}
	return ""
}

// pullJSON is a pull request as GitHub's JSON has it: the fields Pull
// keeps, where GitHub puts them.
type pullJSON struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	State  string `json:"state"`
	Merged bool   `json:"merged"`
	Draft  bool   `json:"draft"`
	Head   struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	HTMLURL string `json:"html_url"`
	Labels  []struct {
		Name string `json:"name"`
	} `json:"labels"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
	MergeCommitSHA string    `json:"merge_commit_sha"`
	CreatedAt      time.Time `json:"created_at"`
	MergedAt       time.Time `json:"merged_at"`
}

// pull is p as a Pull. GitHub's list of pull requests leaves the merged
// field out, so a time of merging says it too.
func (p *pullJSON) pull() Pull {
	var labels []string
	for _, l := range p.Labels {
		labels = append(labels, l.Name)
	}
	return Pull{
		Number:         p.Number,
		Title:          p.Title,
		Body:           p.Body,
		State:          p.State,
		Merged:         p.Merged || !p.MergedAt.IsZero(),
		Draft:          p.Draft,
		HeadRef:        p.Head.Ref,
		HeadSHA:        p.Head.SHA,
		BaseRef:        p.Base.Ref,
		HTMLURL:        p.HTMLURL,
		Labels:         labels,
		Author:         p.User.Login,
		MergeCommitSHA: p.MergeCommitSHA,
		CreatedAt:      p.CreatedAt,
		MergedAt:       p.MergedAt,
	}
}
