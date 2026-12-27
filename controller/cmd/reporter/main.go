// The reporter receives the webhook of SafeShip. After a rollback it writes an
// incident report and, if configured, opens a pull request that corrects Git.
//
// It is separate from the controller, so that the program that can change the
// cluster has no GitHub token, and the one with the token cannot change the cluster.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"safeship.dev/controller/internal/gitops"
	"safeship.dev/controller/internal/incident"
	"safeship.dev/controller/internal/metrics"
)

func main() {
	var address, prometheus string
	var c incident.Collector
	var g gitops.GitHub
	flag.StringVar(&address, "address", ":8080", "Address to listen on.")
	flag.StringVar(&prometheus, "prometheus-url", "", "Prometheus address.")
	flag.StringVar(&c.LokiURL, "loki-url", "", "Loki address. Optional.")
	flag.StringVar(&c.TempoURL, "tempo-url", "", "Tempo address. Optional.")
	flag.StringVar(&g.API, "github-api", "https://api.github.com", "GitHub API address.")
	flag.StringVar(&g.Repository, "github-repository", "", "owner/name of the repository with the desired state. Optional.")
	flag.StringVar(&g.Base, "github-branch", "main", "Branch that holds the desired state.")
	flag.StringVar(&g.Path, "github-path", "gitops/release.yaml", "File that holds the image.")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	client := &http.Client{Timeout: 10 * time.Second}
	c.HTTP, g.HTTP = client, client
	c.Metrics = metrics.Prometheus{URL: prometheus, HTTP: client}
	g.Token = os.Getenv("GITHUB_TOKEN") // an argument would be visible in the process list

	r := newReporter(log, c, nil)
	if g.Repository != "" && g.Token != "" {
		r.propose = g.ProposeRollback
	} else {
		log.Info("No GitHub repository and token, so no pull requests will be opened")
	}

	server := &http.Server{Addr: address, Handler: r.handler(), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("The reporter stopped", "error", err.Error())
		os.Exit(1)
	}
}

// decode reads a message of at most 64 KiB.
func decode(body io.Reader, into any) error {
	if err := json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(into); err != nil {
		return fmt.Errorf("reading the message: %w", err)
	}
	return nil
}
