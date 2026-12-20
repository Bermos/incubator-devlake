/*
Licensed to the Apache Software Foundation (ASF) under one or more
contributor license agreements.  See the NOTICE file distributed with
this work for additional information regarding copyright ownership.
The ASF licenses this file to You under the Apache License, Version 2.0
(the "License"); you may not use this file except in compliance with
the License.  You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Fork-only tool (not meant for upstream). It builds one overview of every
// change made in the Bermos forks: each fork PR, grouped by category, with
// whether it is in the fork's `integration` branch and the state of its
// upstream (apache) PR. It writes the overview as Markdown and, with -issue,
// keeps it as the body of one GitHub issue.
//
//	GITHUB_TOKEN=... go run . -config config.json -out tracker.md -issue
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

type repoCfg struct {
	Fork            string `json:"fork"`
	Upstream        string `json:"upstream"`
	Integration     string `json:"integration"`
	Short           string `json:"short"`
	DefaultCategory string `json:"default_category"`
}

type override struct {
	Repo     string `json:"repo"`
	PR       int    `json:"pr"`
	Category string `json:"category"`
	Branch   string `json:"branch"`
	Note     string `json:"note"`
	// UpstreamPR pins the upstream PR number when branch matching is not possible.
	UpstreamPR int `json:"upstream_pr"`
	// IntegrationRef is checked against integration instead of the PR branch,
	// for PRs whose branch was rebuilt for upstream (cherry-picks, merges of
	// upstream main) while integration holds the original commits.
	IntegrationRef string `json:"integration_ref"`
}

type config struct {
	IssueRepo       string            `json:"issue_repo"`
	IssueTitle      string            `json:"issue_title"`
	Repos           []repoCfg         `json:"repos"`
	Categories      []string          `json:"categories"`
	ScopeCategories map[string]string `json:"scope_categories"`
	Overrides       []override        `json:"overrides"`
	IgnoreBranches  []string          `json:"ignore_branches"`
	ForkOnly        []string          `json:"fork_only"`
}

// ---- GitHub REST client ----

type gh struct {
	token  string
	http   *http.Client
	dryRun bool // print writes instead of sending them
	// base and retryWait are only set by tests.
	base      string
	retryWait func(attempt int) time.Duration
}

// getAttempts is how often a GET is tried. GitHub answers 502/503/504 now and
// then for a few seconds; one such answer used to fail the whole run.
const getAttempts = 4

type httpError struct {
	status int
	body   string
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.status, e.body) }

func (g *gh) do(method, path string, in, out any) error {
	attempts := 1
	if method == "GET" {
		// Only reads are retried: a write that timed out or got a 5xx may still
		// have been applied, and repeating it could post a comment twice.
		attempts = getAttempts
	}
	var err error
	for attempt := 1; ; attempt++ {
		err = g.doOnce(method, path, in, out)
		if attempt >= attempts || !isTransient(err) {
			return err
		}
		wait := time.Duration(1<<attempt) * time.Second // 2s, 4s, 8s
		if g.retryWait != nil {
			wait = g.retryWait(attempt)
		}
		fmt.Fprintf(os.Stderr, "GET %s: %v; retrying in %s\n", path, err, wait)
		time.Sleep(wait)
	}
}

// isTransient reports errors worth retrying: gateway and availability errors
// from GitHub, and network errors such as timeouts or reset connections.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	var he *httpError
	if errors.As(err, &he) {
		return he.status == http.StatusBadGateway || he.status == http.StatusServiceUnavailable || he.status == http.StatusGatewayTimeout
	}
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (g *gh) doOnce(method, path string, in, out any) error {
	if g.dryRun && method != "GET" {
		b, _ := json.MarshalIndent(in, "", "  ")
		fmt.Printf("[dry run] %s %s\n%s\n", method, path, b)
		return nil
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	base := g.base
	if base == "" {
		base = "https://api.github.com/"
	}
	req, err := http.NewRequest(method, base+strings.TrimPrefix(path, "/"), body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return &httpError{resp.StatusCode, strings.TrimSpace(string(b))}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func isStatus(err error, code int) bool {
	he, ok := err.(*httpError)
	return ok && he.status == code
}

type pull struct {
	Number   int     `json:"number"`
	Title    string  `json:"title"`
	State    string  `json:"state"`
	Draft    bool    `json:"draft"`
	MergedAt *string `json:"merged_at"`
	HTMLURL  string  `json:"html_url"`
	Head     struct {
		Ref  string `json:"ref"`
		SHA  string `json:"sha"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (g *gh) pulls(repo string) ([]pull, error) {
	var all []pull
	for page := 1; ; page++ {
		var ps []pull
		if err := g.do("GET", fmt.Sprintf("repos/%s/pulls?state=all&per_page=100&page=%d", repo, page), nil, &ps); err != nil {
			return nil, err
		}
		all = append(all, ps...)
		if len(ps) < 100 {
			return all, nil
		}
	}
}

// branchExists reports whether the branch exists in repo.
func (g *gh) branchExists(repo, branch string) (bool, error) {
	err := g.do("GET", fmt.Sprintf("repos/%s/branches/%s", repo, url.PathEscape(branch)), nil, nil)
	if isStatus(err, 404) {
		return false, nil
	}
	return err == nil, err
}

// missingFrom returns how many commits of head are not in base
// (0 means head is fully contained in base).
func (g *gh) missingFrom(repo, base, head string) (int, error) {
	var c struct {
		AheadBy int `json:"ahead_by"`
	}
	err := g.do("GET", fmt.Sprintf("repos/%s/compare/%s...%s", repo, url.PathEscape(base), url.PathEscape(head)), nil, &c)
	return c.AheadBy, err
}

type upstreamPR struct {
	Number  int
	Title   string
	URL     string
	State   string // open, draft, merged, closed
	HeadRef string // empty if the PR details could not be read
	used    bool
}

// upstreamPRs lists PRs authored by owner in the upstream repo. The search
// API gives state and title; the pulls API (public repos) adds the head
// branch and merge state when the token may read it.
func (g *gh) upstreamPRs(upstream, owner, fork string) ([]*upstreamPR, error) {
	var res []*upstreamPR
	for page := 1; ; page++ {
		var s struct {
			Items []struct {
				Number      int    `json:"number"`
				Title       string `json:"title"`
				State       string `json:"state"`
				HTMLURL     string `json:"html_url"`
				Draft       bool   `json:"draft"`
				PullRequest struct {
					MergedAt *string `json:"merged_at"`
				} `json:"pull_request"`
			} `json:"items"`
		}
		q := url.QueryEscape(fmt.Sprintf("repo:%s is:pr author:%s", upstream, owner))
		if err := g.do("GET", fmt.Sprintf("search/issues?q=%s&per_page=100&page=%d", q, page), nil, &s); err != nil {
			return nil, err
		}
		for _, it := range s.Items {
			if !strings.Contains(it.HTMLURL, "/pull/") {
				continue // the search can return issues too
			}
			u := &upstreamPR{Number: it.Number, Title: it.Title, URL: it.HTMLURL, State: it.State}
			if it.PullRequest.MergedAt != nil {
				u.State = "merged"
			} else if it.State == "open" && it.Draft {
				u.State = "draft"
			}
			var p pull
			if err := g.do("GET", fmt.Sprintf("repos/%s/pulls/%d", upstream, it.Number), nil, &p); err == nil {
				if p.Head.Repo != nil && strings.EqualFold(p.Head.Repo.FullName, fork) {
					u.HeadRef = p.Head.Ref
				} else {
					u.HeadRef = "\x00other-repo"
				}
			}
			res = append(res, u)
		}
		if len(s.Items) < 100 {
			return res, nil
		}
	}
}

// ---- model ----

type change struct {
	Repo        repoCfg
	Category    string
	Title       string
	ForkPR      *pull
	Branch      string
	Note        string
	Integration string
	Upstream    *upstreamPR
}

var scopeRe = regexp.MustCompile(`^\s*([a-zA-Z]+)(?:\(([^)]*)\))?!?:`)

func categorize(cfg *config, rc repoCfg, title string) string {
	if rc.DefaultCategory != "" {
		return rc.DefaultCategory // e.g. everything in the website fork is docs
	}
	if m := scopeRe.FindStringSubmatch(title); m != nil {
		for _, s := range strings.Split(m[2], ",") {
			if c, ok := cfg.ScopeCategories[strings.ToLower(strings.TrimSpace(s))]; ok {
				return c
			}
		}
		if rc.DefaultCategory != "" {
			return rc.DefaultCategory
		}
		if c, ok := cfg.ScopeCategories[strings.ToLower(m[1])]; ok {
			return c
		}
	}
	if rc.DefaultCategory != "" {
		return rc.DefaultCategory
	}
	return "Other"
}

func normTitle(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "…")
	return strings.ToLower(strings.TrimSpace(s))
}

// upstreamByHead finds the upstream PR opened from fork:branch with the pulls
// API. ok is false when the API cannot be used (then fall back to the search).
func (g *gh) upstreamByHead(upstream, fork, branch string) (u *upstreamPR, ok bool) {
	var ps []pull
	owner := strings.Split(fork, "/")[0]
	q := url.QueryEscape(owner + ":" + branch)
	if err := g.do("GET", fmt.Sprintf("repos/%s/pulls?state=all&per_page=10&head=%s", upstream, q), nil, &ps); err != nil {
		return nil, false
	}
	for _, p := range ps { // newest first; prefer an open one
		if p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, fork) {
			continue
		}
		c := &upstreamPR{Number: p.Number, Title: p.Title, URL: p.HTMLURL, State: p.State, HeadRef: p.Head.Ref}
		if p.MergedAt != nil {
			c.State = "merged"
		} else if p.State == "open" && p.Draft {
			c.State = "draft"
		}
		if u == nil || c.State == "open" || c.State == "draft" || (c.State == "merged" && u.State == "closed") {
			u = c
		}
	}
	return u, true
}

func matchUpstream(ups []*upstreamPR, branch, title string) *upstreamPR {
	for _, u := range ups {
		if u.HeadRef != "" && u.HeadRef == branch {
			return u
		}
	}
	// Fallback when head branches cannot be read: same (possibly truncated) title.
	t := normTitle(title)
	for _, u := range ups {
		if u.HeadRef != "" {
			continue
		}
		ut := normTitle(u.Title)
		if ut != "" && (ut == t || strings.HasPrefix(t, ut)) {
			return u
		}
	}
	return nil
}

func integrationStatus(g *gh, rc repoCfg, hasIntegration bool, base, branch, sha string) string {
	if !hasIntegration {
		return "— no `" + rc.Integration + "` branch"
	}
	head := sha
	if branch != "" {
		if ok, err := g.branchExists(rc.Fork, branch); err == nil && ok {
			head = branch
		}
	}
	if head == "" {
		return "? unknown"
	}
	n, err := g.missingFrom(rc.Fork, rc.Integration, head)
	switch {
	case err != nil:
		return "? " + shortErr(err)
	case n == 0:
		return "✅ merged"
	}
	if total, err := g.missingFrom(rc.Fork, base, head); err == nil && total > n {
		return fmt.Sprintf("⚠️ %d of %d commits not merged", n, total)
	}
	return "⬜ not merged"
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

func upstreamCell(u *upstreamPR) (string, string) {
	if u == nil {
		return "—", "⬜ not opened"
	}
	link := fmt.Sprintf("[#%d](%s)", u.Number, u.URL)
	switch u.State {
	case "merged":
		return link, "🟣 merged"
	case "closed":
		return link, "🔴 closed"
	case "draft":
		return link, "📝 draft"
	default:
		return link, "🟢 open"
	}
}

func esc(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

// ---- main ----

func main() {
	cfgPath := flag.String("config", "config.json", "config file")
	out := flag.String("out", "", "write the Markdown here (default stdout)")
	issue := flag.Bool("issue", false, "create or update the tracker issue")
	mode := flag.String("mode", "tracker", "tracker, or an upstream bridge mode: open, comment, mirror")
	repoShort := flag.String("repo", "", "bridge: fork short name from config (devlake, website, helm-chart)")
	branch := flag.String("branch", "", "bridge open: fork branch to open the upstream PR from")
	title := flag.String("title", "", "bridge open: upstream PR title")
	bodyFile := flag.String("body-file", "", "bridge open/comment: file with the Markdown body")
	prNum := flag.Int("pr", 0, "bridge comment: upstream PR number")
	dryRun := flag.Bool("dry-run", false, "bridge: print what would be posted instead of posting")
	flag.Parse()

	raw, err := os.ReadFile(*cfgPath)
	must(err)
	var cfg config
	must(json.Unmarshal(raw, &cfg))

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	g := &gh{token: token, http: &http.Client{Timeout: 30 * time.Second}}

	if *mode != "tracker" {
		must(runBridge(&cfg, *mode, bridgeArgs{repo: *repoShort, branch: *branch, title: *title, bodyFile: *bodyFile, pr: *prNum, dryRun: *dryRun}))
		return
	}

	ignore := map[string]bool{}
	for _, b := range cfg.IgnoreBranches {
		ignore[b] = true
	}
	ovr := map[string]override{}
	for _, o := range cfg.Overrides {
		ovr[fmt.Sprintf("%s#%d", o.Repo, o.PR)] = o
	}

	var changes []*change
	var extras []*change
	var warnings []string
	for _, rc := range cfg.Repos {
		owner := strings.Split(rc.Fork, "/")[0]
		hasIntegration, err := g.branchExists(rc.Fork, rc.Integration)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", rc.Fork, err))
		}
		ups, err := g.upstreamPRs(rc.Upstream, owner, rc.Fork)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s upstream PRs: %v", rc.Upstream, err))
		}
		prs, err := g.pulls(rc.Fork)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s PRs: %v", rc.Fork, err))
		}
		sort.Slice(prs, func(i, j int) bool { return prs[i].Number < prs[j].Number })
		// A later fork PR from the same branch supersedes earlier ones
		// (e.g. a fresh PR opened to track the upstream review).
		latest := map[string]int{}
		for _, p := range prs {
			latest[p.Head.Ref] = p.Number
		}
		for i := range prs {
			p := &prs[i]
			if ignore[p.Head.Ref] || latest[p.Head.Ref] != p.Number || (p.State == "closed" && p.MergedAt == nil) {
				continue // closed without merge: abandoned
			}
			c := &change{Repo: rc, Title: p.Title, ForkPR: p, Branch: p.Head.Ref}
			c.Category = categorize(&cfg, rc, p.Title)
			if o, ok := ovr[fmt.Sprintf("%s#%d", rc.Fork, p.Number)]; ok {
				if o.Category != "" {
					c.Category = o.Category
				}
				if o.Branch != "" {
					c.Branch = o.Branch
				}
				c.Note = o.Note
			}
			sha := p.Head.SHA
			if c.Branch != p.Head.Ref {
				sha = ""
			}
			if o, ok := ovr[fmt.Sprintf("%s#%d", rc.Fork, p.Number)]; ok && o.IntegrationRef != "" {
				c.Integration = integrationStatus(g, rc, hasIntegration, p.Base.Ref, "", o.IntegrationRef)
			} else {
				c.Integration = integrationStatus(g, rc, hasIntegration, p.Base.Ref, c.Branch, sha)
			}
			if u, ok := g.upstreamByHead(rc.Upstream, rc.Fork, c.Branch); ok {
				c.Upstream = u
				for _, x := range ups { // keep it out of the "no fork PR" rows
					if u != nil && x.Number == u.Number {
						x.used = true
					}
				}
			} else {
				c.Upstream = matchUpstream(ups, c.Branch, p.Title)
			}
			if o, ok := ovr[fmt.Sprintf("%s#%d", rc.Fork, p.Number)]; ok && o.UpstreamPR != 0 {
				for _, u := range ups {
					if u.Number == o.UpstreamPR {
						c.Upstream = u
					}
				}
			}
			if c.Upstream != nil {
				c.Upstream.used = true
			}
			changes = append(changes, c)
		}
		for _, u := range ups {
			if u.used || u.HeadRef == "\x00other-repo" {
				continue
			}
			c := &change{Repo: rc, Title: u.Title, Upstream: u, Branch: u.HeadRef}
			c.Category = categorize(&cfg, rc, u.Title)
			if u.HeadRef != "" {
				c.Integration = integrationStatus(g, rc, hasIntegration, "main", u.HeadRef, "")
			} else {
				c.Integration = "? branch unknown"
			}
			extras = append(extras, c)
		}
	}
	changes = append(changes, extras...)

	md := render(&cfg, changes, warnings)
	if *out == "" {
		fmt.Print(md)
	} else {
		must(os.WriteFile(*out, []byte(md), 0o644))
	}
	if *issue {
		must(upsertIssue(g, cfg.IssueRepo, cfg.IssueTitle, md))
	}
}

func render(cfg *config, changes []*change, warnings []string) string {
	byCat := map[string][]*change{}
	for _, c := range changes {
		byCat[c.Category] = append(byCat[c.Category], c)
	}
	cats := append([]string{}, cfg.Categories...)
	known := map[string]bool{}
	for _, c := range cats {
		known[c] = true
	}
	for c := range byCat {
		if !known[c] {
			cats = append(cats, c)
		}
	}

	var inInt, upOpen, upMerged, notUp int
	for _, c := range changes {
		if strings.HasPrefix(c.Integration, "✅") {
			inInt++
		}
		switch {
		case c.Upstream == nil:
			notUp++
		case c.Upstream.State == "merged":
			upMerged++
		default:
			if c.Upstream.State != "closed" {
				upOpen++
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<!-- generated by .github/fork-tracker on the integration branch; edits to this body are overwritten -->\n")
	fmt.Fprintf(&b, "All code changes made in the Bermos forks, grouped by area. **Integration** says whether the fork PR's branch is fully merged into the fork's `integration` branch (what gets deployed). **Upstream** is the state of the PR to apache, if one was opened.\n\n")
	fmt.Fprintf(&b, "**%d changes** · %d in integration · %d upstream PRs open · %d merged upstream · %d not opened upstream yet\n\n", len(changes), inInt, upOpen, upMerged, notUp)
	fmt.Fprintf(&b, "_Updated %s by the `fork-tracker` workflow (on push to `integration`, every 6 hours, and on demand)._\n\n", time.Now().UTC().Format("2006-01-02 15:04 UTC"))

	for _, cat := range cats {
		cs := byCat[cat]
		if len(cs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "### %s\n\n", cat)
		b.WriteString("| Change | Repo | Fork PR | Integration | Upstream PR | Upstream |\n|---|---|---|---|---|---|\n")
		for _, c := range cs {
			fork := "—"
			if c.ForkPR != nil {
				fork = fmt.Sprintf("[#%d](%s)", c.ForkPR.Number, c.ForkPR.HTMLURL)
				if c.ForkPR.Base.Ref != "main" {
					fork += fmt.Sprintf(" (on `%s`)", c.ForkPR.Base.Ref)
				}
			}
			title := esc(c.Title)
			if c.Note != "" {
				title += "<br><sub>" + esc(c.Note) + "</sub>"
			}
			if c.ForkPR == nil && c.Branch != "" {
				title += "<br><sub>branch `" + esc(c.Branch) + "`, no fork PR</sub>"
			}
			upLink, upState := upstreamCell(c.Upstream)
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", title, c.Repo.Short, fork, c.Integration, upLink, upState)
		}
		b.WriteString("\n")
	}
	if len(cfg.ForkOnly) > 0 {
		b.WriteString("### Fork-only (not meant for upstream)\n\n")
		for _, f := range cfg.ForkOnly {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
	}
	if len(warnings) > 0 {
		b.WriteString("<details><summary>Warnings from the last run</summary>\n\n")
		for _, w := range warnings {
			fmt.Fprintf(&b, "- %s\n", esc(w))
		}
		b.WriteString("\n</details>\n\n")
	}
	b.WriteString("<sub>Categories and notes: `.github/fork-tracker/config.json` on `integration`. New fork PRs appear automatically, categorised by their conventional-commit scope.</sub>\n")
	return b.String()
}

func upsertIssue(g *gh, repo, title, body string) error {
	for page := 1; ; page++ {
		var is []struct {
			Number      int    `json:"number"`
			Title       string `json:"title"`
			PullRequest any    `json:"pull_request"`
		}
		if err := g.do("GET", fmt.Sprintf("repos/%s/issues?state=open&per_page=100&page=%d", repo, page), nil, &is); err != nil {
			return err
		}
		for _, i := range is {
			if i.PullRequest == nil && i.Title == title {
				fmt.Fprintf(os.Stderr, "updating issue #%d\n", i.Number)
				return g.do("PATCH", fmt.Sprintf("repos/%s/issues/%d", repo, i.Number), map[string]string{"body": body}, nil)
			}
		}
		if len(is) < 100 {
			break
		}
	}
	var created struct {
		Number int `json:"number"`
	}
	err := g.do("POST", fmt.Sprintf("repos/%s/issues", repo), map[string]string{"title": title, "body": body}, &created)
	if err == nil {
		fmt.Fprintf(os.Stderr, "created issue #%d\n", created.Number)
	}
	return err
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
