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

package main

// Upstream bridge (fork-only). Lets the fork owner run the upstream PR flow
// from the fork with one token (UPSTREAM_TOKEN, a classic token with the
// public_repo scope, acting as the fork owner):
//
//	open    open the apache PR from a fork branch
//	comment post a comment on an apache PR
//	mirror  copy new apache comments, reviews, inline comments, failed checks
//	        and the final merged/closed state into the matching fork PR
//
// Everything the bridge posts carries bridgeMarker, so mirror skips it.

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

const bridgeMarker = "<!-- via upstream-bridge -->"

type bridgeArgs struct {
	repo, branch, title, bodyFile string
	pr                            int
	dryRun                        bool
}

func runBridge(cfg *config, mode string, a bridgeArgs) error {
	token := os.Getenv("UPSTREAM_TOKEN")
	if token == "" {
		return fmt.Errorf("UPSTREAM_TOKEN is not set (classic token with public_repo scope, saved as a repository secret)")
	}
	g := &gh{token: token, http: &http.Client{Timeout: 30 * time.Second}, dryRun: a.dryRun}
	switch mode {
	case "open":
		rc, err := findRepo(cfg, a.repo)
		if err != nil {
			return err
		}
		body, err := readBody(a.bodyFile)
		if err != nil {
			return err
		}
		return bridgeOpen(g, rc, a.branch, a.title, body)
	case "comment":
		rc, err := findRepo(cfg, a.repo)
		if err != nil {
			return err
		}
		body, err := readBody(a.bodyFile)
		if err != nil {
			return err
		}
		if a.pr == 0 {
			return fmt.Errorf("-pr is required")
		}
		return g.do("POST", fmt.Sprintf("repos/%s/issues/%d/comments", rc.Upstream, a.pr),
			map[string]string{"body": body + "\n\n" + bridgeMarker}, nil)
	case "mirror":
		var errs []string
		for _, rc := range cfg.Repos {
			if err := bridgeMirror(g, rc); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", rc.Fork, err))
			}
		}
		if len(errs) > 0 {
			return fmt.Errorf("%s", strings.Join(errs, "; "))
		}
		return nil
	}
	return fmt.Errorf("unknown mode %q", mode)
}

func findRepo(cfg *config, short string) (repoCfg, error) {
	for _, rc := range cfg.Repos {
		if rc.Short == short || rc.Fork == short {
			return rc, nil
		}
	}
	return repoCfg{}, fmt.Errorf("unknown repo %q", short)
}

func readBody(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("-body-file is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(string(b))
	if body == "" {
		return "", fmt.Errorf("body is empty")
	}
	return body, nil
}

func bridgeOpen(g *gh, rc repoCfg, branch, title, body string) error {
	if branch == "" || title == "" {
		return fmt.Errorf("-branch and -title are required")
	}
	if u, ok := g.upstreamByHead(rc.Upstream, rc.Fork, branch); ok && u != nil && (u.State == "open" || u.State == "draft") {
		fmt.Printf("already open: %s\n", u.URL)
		return nil
	}
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.do("GET", "repos/"+rc.Upstream, nil, &repo); err != nil {
		return err
	}
	owner := strings.Split(rc.Fork, "/")[0]
	var created struct {
		HTMLURL string `json:"html_url"`
	}
	err := g.do("POST", fmt.Sprintf("repos/%s/pulls", rc.Upstream), map[string]any{
		"title":                 title,
		"head":                  owner + ":" + branch,
		"base":                  repo.DefaultBranch,
		"body":                  body + "\n\n" + bridgeMarker,
		"maintainer_can_modify": true,
	}, &created)
	if err == nil {
		fmt.Printf("opened %s\n", created.HTMLURL)
	}
	return err
}

// ---- mirror ----

type ghUser struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type mirrorItem struct {
	key  string // stable id, used in the dedup marker
	when string
	text string
}

func mirrorMarker(key string) string { return "<!-- upstream-mirror:" + key + " -->" }

func bridgeMirror(g *gh, rc repoCfg) error {
	prs, err := g.pulls(rc.Fork)
	if err != nil {
		return err
	}
	// Latest fork PR per head branch.
	byRef := map[string]*pull{}
	for i := range prs {
		p := &prs[i]
		if cur, ok := byRef[p.Head.Ref]; !ok || p.Number > cur.Number {
			byRef[p.Head.Ref] = p
		}
	}
	refs := make([]string, 0, len(byRef))
	for r := range byRef {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		fp := byRef[ref]
		u, ok := g.upstreamByHead(rc.Upstream, rc.Fork, ref)
		if !ok || u == nil {
			continue
		}
		seen, err := mirroredKeys(g, rc.Fork, fp.Number)
		if err != nil {
			return err
		}
		if u.State != "open" && u.State != "draft" && len(seen) == 0 {
			continue // finished before mirroring started: no history dump
		}
		items, err := upstreamItems(g, rc.Upstream, u)
		if err != nil {
			return err
		}
		for _, it := range items {
			if seen[it.key] {
				continue
			}
			body := fmt.Sprintf("%s\n**From upstream [%s#%d](%s)** · %s\n\n%s", mirrorMarker(it.key), rc.Upstream, u.Number, u.URL, it.when, it.text)
			if err := g.do("POST", fmt.Sprintf("repos/%s/issues/%d/comments", rc.Fork, fp.Number), map[string]string{"body": body}, nil); err != nil {
				return err
			}
			fmt.Printf("%s#%d <- %s\n", rc.Fork, fp.Number, it.key)
		}
	}
	return nil
}

func mirroredKeys(g *gh, repo string, n int) (map[string]bool, error) {
	seen := map[string]bool{}
	for page := 1; ; page++ {
		var cs []struct {
			Body string `json:"body"`
		}
		if err := g.do("GET", fmt.Sprintf("repos/%s/issues/%d/comments?per_page=100&page=%d", repo, n, page), nil, &cs); err != nil {
			return nil, err
		}
		for _, c := range cs {
			if i := strings.Index(c.Body, "<!-- upstream-mirror:"); i >= 0 {
				rest := c.Body[i+len("<!-- upstream-mirror:"):]
				if j := strings.Index(rest, " -->"); j >= 0 {
					seen[rest[:j]] = true
				}
			}
		}
		if len(cs) < 100 {
			return seen, nil
		}
	}
}

func quote(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, bridgeMarker, ""))
	if s == "" {
		return "> _(no text)_"
	}
	return "> " + strings.ReplaceAll(s, "\n", "\n> ")
}

func ours(body string) bool { return strings.Contains(body, bridgeMarker) }

func upstreamItems(g *gh, upstream string, u *upstreamPR) ([]mirrorItem, error) {
	var items []mirrorItem

	var ics []struct {
		ID        int64  `json:"id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
	}
	if err := g.do("GET", fmt.Sprintf("repos/%s/issues/%d/comments?per_page=100", upstream, u.Number), nil, &ics); err != nil {
		return nil, err
	}
	for _, c := range ics {
		if ours(c.Body) {
			continue
		}
		items = append(items, mirrorItem{fmt.Sprintf("ic:%d", c.ID), c.CreatedAt,
			fmt.Sprintf("[Comment](%s) by @%s:\n\n%s", c.HTMLURL, c.User.Login, quote(c.Body))})
	}

	var rvs []struct {
		ID          int64  `json:"id"`
		User        ghUser `json:"user"`
		Body        string `json:"body"`
		State       string `json:"state"`
		SubmittedAt string `json:"submitted_at"`
		HTMLURL     string `json:"html_url"`
	}
	if err := g.do("GET", fmt.Sprintf("repos/%s/pulls/%d/reviews?per_page=100", upstream, u.Number), nil, &rvs); err != nil {
		return nil, err
	}
	for _, r := range rvs {
		if ours(r.Body) || (r.State == "COMMENTED" && strings.TrimSpace(r.Body) == "") {
			continue // inline-only reviews are mirrored comment by comment
		}
		items = append(items, mirrorItem{fmt.Sprintf("rv:%d", r.ID), r.SubmittedAt,
			fmt.Sprintf("[Review](%s) by @%s: **%s**\n\n%s", r.HTMLURL, r.User.Login, strings.ToLower(strings.ReplaceAll(r.State, "_", " ")), quote(r.Body))})
	}

	var rcs []struct {
		ID        int64  `json:"id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		Path      string `json:"path"`
		Line      *int   `json:"line"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
		InReplyTo *int64 `json:"in_reply_to_id"`
	}
	if err := g.do("GET", fmt.Sprintf("repos/%s/pulls/%d/comments?per_page=100", upstream, u.Number), nil, &rcs); err != nil {
		return nil, err
	}
	for _, c := range rcs {
		if ours(c.Body) {
			continue
		}
		where := "`" + c.Path + "`"
		if c.Line != nil {
			where = fmt.Sprintf("`%s` line %d", c.Path, *c.Line)
		}
		kind := "Inline comment"
		if c.InReplyTo != nil {
			kind = fmt.Sprintf("Reply in thread %d", *c.InReplyTo)
		}
		items = append(items, mirrorItem{fmt.Sprintf("rc:%d", c.ID), c.CreatedAt,
			fmt.Sprintf("[%s](%s) by @%s on %s (id %d):\n\n%s", kind, c.HTMLURL, c.User.Login, where, c.ID, quote(c.Body))})
	}

	// Failed checks on the current upstream head.
	var p pull
	if err := g.do("GET", fmt.Sprintf("repos/%s/pulls/%d", upstream, u.Number), nil, &p); err != nil {
		return nil, err
	}
	var crs struct {
		CheckRuns []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			Conclusion  string `json:"conclusion"`
			HTMLURL     string `json:"html_url"`
			CompletedAt string `json:"completed_at"`
		} `json:"check_runs"`
	}
	if err := g.do("GET", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", upstream, p.Head.SHA), nil, &crs); err != nil {
		return nil, err
	}
	for _, c := range crs.CheckRuns {
		if c.Conclusion == "failure" || c.Conclusion == "timed_out" || c.Conclusion == "action_required" {
			items = append(items, mirrorItem{fmt.Sprintf("ck:%d", c.ID), c.CompletedAt,
				fmt.Sprintf("Check **%s** %s on `%s`: %s", c.Name, c.Conclusion, p.Head.SHA[:7], c.HTMLURL)})
		}
	}

	if u.State == "merged" || u.State == "closed" {
		items = append(items, mirrorItem{"state:" + u.State, time.Now().UTC().Format(time.RFC3339),
			fmt.Sprintf("The upstream PR was **%s**.", u.State)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].when < items[j].when })
	return items, nil
}
