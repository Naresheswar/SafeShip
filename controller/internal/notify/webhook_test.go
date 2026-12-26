package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSend(t *testing.T) {
	var got Message
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	want := Message{ID: "1", Release: "r", Outcome: "RolledBack", Reason: "errors"}
	if err := Send(context.Background(), server.Client(), server.URL, want); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("received %+v; want %+v", got, want)
	}
}

func TestSendErrorsHideTheURL(t *testing.T) {
	rejecting := httptest.NewServer(http.NotFoundHandler())
	defer rejecting.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for _, target := range []string{rejecting.URL + "/secret-token", closed.URL + "/secret-token", "://secret-token"} {
		err := Send(context.Background(), http.DefaultClient, target, Message{})
		if err == nil {
			t.Errorf("%s: error = nil; want an error", target)
		} else if strings.Contains(err.Error(), "secret-token") {
			t.Errorf("error reveals the URL: %v", err)
		}
	}
}
