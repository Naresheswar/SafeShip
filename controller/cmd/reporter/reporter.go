package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"safeship.dev/controller/internal/gitops"
	"safeship.dev/controller/internal/incident"
	"safeship.dev/controller/internal/notify"
)

const (
	replyWithin = 4 * time.Second // the controller waits 5 seconds
	jobTimeout  = 45 * time.Second
	keepReports = 100
)

type job struct {
	done   chan struct{}
	report string
	err    error
}

// reporter has no queue of its own. While a job runs it answers "try again", and
// the controller does, because it repeats messages until they are accepted.
// So a restart of the reporter loses nothing that was not finished.
type reporter struct {
	log       *slog.Logger
	collector incident.Collector
	propose   func(ctx context.Context, release, bad, good, body string) (string, error)

	mu    sync.Mutex
	jobs  map[string]*job
	order []string
}

func newReporter(log *slog.Logger, c incident.Collector, propose func(context.Context, string, string, string, string) (string, error)) *reporter {
	return &reporter{log: log, collector: c, propose: propose, jobs: map[string]*job{}}
}

func (r *reporter) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /reports/{release}", r.show)
	mux.HandleFunc("POST /", r.receive)
	return mux
}

func (r *reporter) receive(w http.ResponseWriter, req *http.Request) {
	var m notify.Message
	if err := decode(req.Body, &m); err != nil || m.ID == "" || m.Release == "" {
		http.Error(w, "not a SafeShip message", http.StatusBadRequest)
		return
	}
	if m.Outcome != "RolledBack" {
		r.log.Info("Release finished", "release", m.Release, "outcome", m.Outcome, "reason", m.Reason)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	r.mu.Lock()
	j := r.jobs[m.Release]
	if j == nil {
		j = &job{done: make(chan struct{})}
		r.jobs[m.Release] = j
		r.order = append(r.order, m.Release)
		if len(r.order) > keepReports {
			delete(r.jobs, r.order[0])
			r.order = r.order[1:]
		}
		go r.work(m, j)
	}
	r.mu.Unlock()

	select {
	case <-j.done:
	case <-time.After(replyWithin):
		http.Error(w, "still working", http.StatusServiceUnavailable)
		return
	}
	if j.err != nil {
		http.Error(w, "the report is not complete", http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *reporter) work(m notify.Message, j *job) {
	defer close(j.done)
	ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
	defer cancel()
	report, err := r.collector.Collect(ctx, m)
	if err == nil {
		j.report = report.Markdown()
		if r.propose != nil {
			var link string
			link, err = r.propose(ctx, m.Release, m.Image, m.StableImage, report.Summary()+
				"\nMerging this makes Git match what is running. Logs and traces are in the report inside the cluster.\n")
			if errors.Is(err, gitops.ErrNothingToDo) {
				err = nil
			}
			if link != "" {
				j.report += "\nPull request: " + link + "\n"
			}
		}
	}
	if err != nil {
		j.err = err
		r.log.Error("The report failed and will be tried again", "release", m.Release, "error", err.Error())
		r.forget(m.Release, j)
		return
	}
	r.log.Info("Release was rolled back", "release", m.Release, "reason", m.Reason, "report", j.report)
}

// forget lets the next message start the job again.
func (r *reporter) forget(release string, j *job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.jobs[release] == j {
		delete(r.jobs, release)
		for i, name := range r.order {
			if name == release {
				r.order = append(r.order[:i], r.order[i+1:]...)
				break
			}
		}
	}
}

func (r *reporter) show(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	j := r.jobs[req.PathValue("release")]
	r.mu.Unlock()
	if j == nil {
		http.NotFound(w, req)
		return
	}
	select {
	case <-j.done:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(j.report))
	default:
		http.Error(w, "still working", http.StatusServiceUnavailable)
	}
}
