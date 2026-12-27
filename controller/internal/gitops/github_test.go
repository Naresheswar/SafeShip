package gitops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeGitHub keeps one file per branch, like the real API.
type fakeGitHub struct {
	files     map[string]string
	pulls     []map[string]string
	failPulls int // number of times that opening a pull request fails
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var in map[string]string
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	path := strings.TrimPrefix(r.URL.Path, "/repos/me/app")
	switch {
	case r.Method == http.MethodGet && path == "/pulls":
		out := []map[string]string{}
		for _, p := range f.pulls {
			if "me:"+p["head"] == r.URL.Query().Get("head") {
				out = append(out, map[string]string{"html_url": "https://pull/1"})
			}
		}
		reply(out)
	case r.Method == http.MethodPost && path == "/pulls":
		if f.failPulls > 0 {
			f.failPulls--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		f.pulls = append(f.pulls, in)
		reply(map[string]string{"html_url": "https://pull/1"})
	case path == "/git/ref/heads/main":
		reply(map[string]any{"object": map[string]string{"sha": "c1"}})
	case path == "/git/refs":
		branch := strings.TrimPrefix(in["ref"], "refs/heads/")
		if _, exists := f.files[branch]; exists {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		f.files[branch] = f.files["main"]
	case r.Method == http.MethodGet && path == "/contents/gitops/image.yaml":
		reply(map[string]string{"sha": "f1", "content": base64.StdEncoding.EncodeToString([]byte(f.files[r.URL.Query().Get("ref")]))})
	case r.Method == http.MethodPut && path == "/contents/gitops/image.yaml":
		raw, _ := base64.StdEncoding.DecodeString(in["content"])
		f.files[in["branch"]] = string(raw)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestProposeRollback(t *testing.T) {
	fake := &fakeGitHub{files: map[string]string{"main": "image: bad\n"}, failPulls: 1}
	server := httptest.NewServer(fake)
	defer server.Close()
	g := GitHub{API: server.URL, Repository: "me/app", Token: "token", Base: "main", Path: "gitops/image.yaml", HTTP: server.Client()}

	// The first try stops halfway. Later tries finish the work and never repeat it.
	if _, err := g.ProposeRollback(context.Background(), "r1", "bad", "good", "why"); err == nil {
		t.Fatal("error = nil; want the failure of the first try")
	}
	for range 2 {
		link, err := g.ProposeRollback(context.Background(), "r1", "bad", "good", "why")
		if err != nil || link != "https://pull/1" {
			t.Fatalf("link = %q, error = %v", link, err)
		}
	}
	if len(fake.pulls) != 1 {
		t.Errorf("%d pull requests; want 1", len(fake.pulls))
	}
	if got := fake.files["safeship/rollback-r1"]; got != "image: good\n" {
		t.Errorf("file on the new branch = %q", got)
	}
	if fake.files["main"] != "image: bad\n" {
		t.Error("main was changed without a review")
	}
}

func TestNothingToDo(t *testing.T) {
	fake := &fakeGitHub{files: map[string]string{"main": "image: other\n"}}
	server := httptest.NewServer(fake)
	defer server.Close()
	g := GitHub{API: server.URL, Repository: "me/app", Token: "token", Base: "main", Path: "gitops/image.yaml", HTTP: server.Client()}
	if _, err := g.ProposeRollback(context.Background(), "r1", "bad", "good", ""); !errors.Is(err, ErrNothingToDo) {
		t.Errorf("error = %v; want ErrNothingToDo", err)
	}
	if len(fake.files) != 1 {
		t.Error("a branch was created for nothing")
	}
}

func TestErrorsHideTheToken(t *testing.T) {
	server := httptest.NewServer(&fakeGitHub{})
	defer server.Close()
	g := GitHub{API: server.URL, Repository: "me/app", Token: "wrong-secret", Base: "main", Path: "x", HTTP: server.Client()}
	_, err := g.ProposeRollback(context.Background(), "r1", "bad", "good", "")
	if err == nil || strings.Contains(err.Error(), "wrong-secret") {
		t.Errorf("error = %v", err)
	}
}
