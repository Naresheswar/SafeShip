// Package gitops opens a pull request that removes a rejected image from Git.
// Without it, Git would still ask for the version that was rolled back.
package gitops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// GitHub needs a token that may write contents and pull requests of one repository.
type GitHub struct {
	API        string // https://api.github.com
	Repository string // owner/name
	Token      string
	Base       string // the branch that Argo CD follows
	Path       string // the file that holds the image
	HTTP       *http.Client
}

// ErrNothingToDo means that Git does not ask for the rejected image.
var ErrNothingToDo = errors.New("git does not contain the rejected image")

// ProposeRollback replaces bad with good and returns the address of the pull
// request. A person still decides whether to merge. Calling it again is safe.
func (g GitHub) ProposeRollback(ctx context.Context, release, bad, good, body string) (string, error) {
	repo := "/repos/" + g.Repository
	branch := "safeship/rollback-" + release

	owner, _, _ := strings.Cut(g.Repository, "/")
	var open []struct {
		HTMLURL string `json:"html_url"`
	}
	query := url.Values{"head": {owner + ":" + branch}, "base": {g.Base}, "state": {"all"}}
	if err := g.call(ctx, http.MethodGet, repo+"/pulls?"+query.Encode(), nil, &open); err != nil {
		return "", err
	}
	if len(open) > 0 {
		return open[0].HTMLURL, nil
	}

	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := g.call(ctx, http.MethodGet, repo+"/git/ref/heads/"+g.Base, nil, &ref); err != nil {
		return "", err
	}
	text, _, err := g.read(ctx, g.Base)
	if err != nil {
		return "", err
	}
	if !strings.Contains(text, bad) || good == "" || bad == good {
		return "", ErrNothingToDo
	}

	err = g.call(ctx, http.MethodPost, repo+"/git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": ref.Object.SHA}, nil)
	var status statusError
	if err != nil && !(errors.As(err, &status) && status == http.StatusUnprocessableEntity) { // 422: an earlier try made it
		return "", err
	}
	text, sha, err := g.read(ctx, branch)
	if err != nil {
		return "", err
	}
	if strings.Contains(text, bad) {
		err = g.call(ctx, http.MethodPut, repo+"/contents/"+g.Path, map[string]string{
			"message": "Return to the image that is running after the rollback of " + release,
			"content": base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(text, bad, good))),
			"sha":     sha, "branch": branch,
		}, nil)
		if err != nil {
			return "", err
		}
	}
	var pull struct {
		HTMLURL string `json:"html_url"`
	}
	err = g.call(ctx, http.MethodPost, repo+"/pulls", map[string]string{
		"title": "Roll back " + release, "head": branch, "base": g.Base, "body": body,
	}, &pull)
	return pull.HTMLURL, err
}

func (g GitHub) read(ctx context.Context, branch string) (text, sha string, err error) {
	var file struct {
		Content string `json:"content"`
		SHA     string `json:"sha"`
	}
	path := "/repos/" + g.Repository + "/contents/" + g.Path + "?ref=" + url.QueryEscape(branch)
	if err := g.call(ctx, http.MethodGet, path, nil, &file); err != nil {
		return "", "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
	return string(raw), file.SHA, err
}

type statusError int

func (s statusError) Error() string {
	return fmt.Sprintf("GitHub returned %d %s", int(s), http.StatusText(int(s)))
}

func (g GitHub) call(ctx context.Context, method, path string, send, receive any) error {
	var body io.Reader
	if send != nil {
		raw, err := json.Marshal(send)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.API+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("calling GitHub: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(resp.StatusCode)
	}
	if receive == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(receive)
}
