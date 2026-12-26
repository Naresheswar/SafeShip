package controller

import (
	"github.com/prometheus/client_golang/prometheus"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"

	"safeship.dev/controller/api/v1alpha1"
)

// These feed the Grafana dashboard. Gauges are set from the saved status,
// so they are correct again right after a restart.
var (
	canaryWeight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "safeship_canary_weight_percent", Help: "Traffic sent to the new version.",
	}, []string{"app"})
	currentStep = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "safeship_current_step", Help: "Current traffic step, starting at 1. 0 means no active release.",
	}, []string{"app"})
	releaseInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "safeship_release_started_timestamp_seconds", Help: "One series per release, with its phase and reason.",
	}, []string{"app", "release", "phase", "reason"})
	decisions = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "safeship_decisions_total", Help: "Health checks by result.",
	}, []string{"app", "result"})
	finished = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "safeship_releases_finished_total", Help: "Finished releases by outcome.",
	}, []string{"app", "outcome"})
)

func init() {
	ctrlmetrics.Registry.MustRegister(canaryWeight, currentStep, releaseInfo, decisions, finished)
}

func export(sr *v1alpha1.SafeRelease) {
	st := &sr.Status
	forget(sr.Name)
	releaseInfo.WithLabelValues(sr.Spec.AppName, sr.Name, string(st.Phase), st.Reason).Set(float64(sr.CreationTimestamp.Unix()))

	if !st.Phase.Finished() && st.Phase != v1alpha1.PhasePending {
		canaryWeight.WithLabelValues(sr.Spec.AppName).Set(float64(st.CanaryWeight))
		currentStep.WithLabelValues(sr.Spec.AppName).Set(float64(st.CurrentStep + 1))
	}
}

// countFinished runs once, when a release ends.
func countFinished(sr *v1alpha1.SafeRelease) {
	finished.WithLabelValues(sr.Spec.AppName, string(sr.Status.Phase)).Inc()
	if sr.Status.StartedAt != nil {
		canaryWeight.WithLabelValues(sr.Spec.AppName).Set(0)
		currentStep.WithLabelValues(sr.Spec.AppName).Set(0)
	}
}

func forget(release string) {
	releaseInfo.DeletePartialMatch(prometheus.Labels{"release": release})
}
