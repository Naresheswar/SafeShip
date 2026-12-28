// Package controller moves a SafeRelease from start to finish.
//
// Every reconcile does the same three things: read the saved status, make the
// cluster match it, then move at most one step forward and save again. Nothing
// is kept in memory, so running twice is safe and a restart loses nothing.
package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"safeship.dev/controller/api/v1alpha1"
	"safeship.dev/controller/internal/analysis"
	"safeship.dev/controller/internal/metrics"
	"safeship.dev/controller/internal/notify"
)

const (
	finalizer = "safeship.dev/restore-traffic"

	pollInterval       = 2 * time.Second  // while waiting for pods
	drainTime          = 5 * time.Second  // between moving traffic away and deleting pods
	minWindow          = 10 * time.Second // two scrapes, the least Prometheus needs
	maxWebhookAttempts = 6
)

// SafeReleaseReconciler reconciles a SafeRelease object.
type SafeReleaseReconciler struct {
	client.Client
	// Secrets reads Secrets directly, so the controller needs no permission to list them.
	Secrets  client.Reader
	Metrics  metrics.MirrorSource
	HTTP     *http.Client
	Recorder events.EventRecorder
	Now      func() time.Time
}

func (r *SafeReleaseReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	sr := &v1alpha1.SafeRelease{}
	if err := r.Get(ctx, req.NamespacedName, sr); err != nil {
		if apierrors.IsNotFound(err) {
			forget(req.Name)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// Patch sends only the finalizer. A full update would also rewrite the spec
	// ("60s" becomes "1m0s"), which the API rejects because the spec is fixed.
	metadata := client.MergeFromWithOptions(sr.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if !sr.DeletionTimestamp.IsZero() {
		if sr.Status.Phase.Finished() || sr.Status.Phase == "" {
			if controllerutil.RemoveFinalizer(sr, finalizer) {
				return ctrl.Result{}, r.Patch(ctx, sr, metadata)
			}
			return ctrl.Result{}, nil
		}
	} else if controllerutil.AddFinalizer(sr, finalizer) {
		if err := r.Patch(ctx, sr, metadata); err != nil {
			return ctrl.Result{}, err
		}
	}

	before := sr.Status.DeepCopy()
	result, stepErr := r.step(ctx, sr)
	if !equality.Semantic.DeepEqual(*before, sr.Status) {
		// A conflict means that this pass used old data. Kubernetes rejects the
		// write, and the next pass starts again from the current state.
		if err := r.Status().Update(ctx, sr); err != nil {
			return ctrl.Result{}, err
		}
		if before.Phase != sr.Status.Phase {
			r.announce(ctx, sr, before.Phase)
			result.RequeueAfter = time.Millisecond
		}
	}
	export(sr)
	return result, stepErr
}

// step does the work of the current phase.
func (r *SafeReleaseReconciler) step(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	st := &sr.Status
	if st.Phase.Finished() {
		return r.notify(ctx, sr)
	}
	if !sr.DeletionTimestamp.IsZero() && st.Phase != v1alpha1.PhaseRollingBack {
		r.beginRollback(sr, "the SafeRelease was deleted")
		return ctrl.Result{}, nil
	}

	switch st.Phase {
	case "", v1alpha1.PhasePending, v1alpha1.PhaseStarting, v1alpha1.PhaseProgressing, v1alpha1.PhasePaused:
		others, err := r.activeReleases(ctx, sr)
		if err != nil {
			return ctrl.Result{}, err
		}
		for i := range others {
			if newer(&others[i], sr) {
				r.supersede(sr, others[i].Name)
				return ctrl.Result{}, nil
			}
		}
		if (st.Phase == "" || st.Phase == v1alpha1.PhasePending) && len(others) > 0 {
			if st.Phase == "" {
				r.setPhase(sr, v1alpha1.PhasePending)
			}
			return ctrl.Result{RequeueAfter: pollInterval}, nil // the older release ends first
		}
	}

	switch st.Phase {
	case "", v1alpha1.PhasePending:
		return r.begin(ctx, sr)
	case v1alpha1.PhaseStarting:
		return r.startCanary(ctx, sr)
	case v1alpha1.PhaseProgressing, v1alpha1.PhasePaused:
		return r.progress(ctx, sr)
	case v1alpha1.PhasePromoting:
		return r.promote(ctx, sr)
	case v1alpha1.PhaseRollingBack:
		return r.rollBack(ctx, sr)
	}
	return ctrl.Result{}, fmt.Errorf("unknown phase %q", st.Phase)
}

// begin records which version to return to if anything goes wrong.
func (r *SafeReleaseReconciler) begin(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	stable := &appsv1.Deployment{}
	if err := r.Get(ctx, stableKey(sr), stable); apierrors.IsNotFound(err) {
		r.finish(sr, v1alpha1.PhaseFailed, fmt.Sprintf("Deployment %s does not exist", stableKey(sr).Name))
		return ctrl.Result{}, nil
	} else if err != nil {
		return ctrl.Result{}, err
	}
	now := r.now()
	sr.Status.StartedAt = &now
	sr.Status.StableImage = stable.Spec.Template.Spec.Containers[0].Image
	if sr.Status.StableImage == sr.Spec.Image {
		r.finish(sr, v1alpha1.PhaseSucceeded, "this image is already running")
		return ctrl.Result{}, nil
	}
	r.setPhase(sr, v1alpha1.PhaseStarting)
	return ctrl.Result{}, nil
}

// startCanary creates the new pods and waits until they are ready. They get no traffic yet.
func (r *SafeReleaseReconciler) startCanary(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	canary := &appsv1.Deployment{}
	err := r.Get(ctx, canaryKey(sr), canary)
	switch {
	case apierrors.IsNotFound(err):
		stable := &appsv1.Deployment{}
		if err := r.Get(ctx, stableKey(sr), stable); err != nil {
			return ctrl.Result{}, err
		}
		canary = canaryFrom(stable, sr)
		if err := controllerutil.SetControllerReference(sr, canary, r.Scheme()); err != nil {
			return ctrl.Result{}, err
		}
		if err := r.Create(ctx, canary); rejected(err) {
			// For example an unsigned image. Trying again would never help.
			r.beginRollback(sr, "Kubernetes refused the new version: "+shorten(err.Error(), 300))
			return ctrl.Result{}, nil
		} else if err != nil && !apierrors.IsAlreadyExists(err) {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: pollInterval}, nil
	case err != nil:
		return ctrl.Result{}, err
	case !metav1.IsControlledBy(canary, sr):
		// Never take over or delete something that SafeShip did not create.
		// Leftovers of an older release are already being deleted.
		if owner := metav1.GetControllerOf(canary); owner == nil || owner.Kind != "SafeRelease" {
			r.finish(sr, v1alpha1.PhaseFailed, fmt.Sprintf("Deployment %s already exists and is not managed by SafeShip", canary.Name))
			return ctrl.Result{}, nil
		}
	case ready(canary):
		r.setPhase(sr, v1alpha1.PhaseProgressing)
		return ctrl.Result{}, nil
	}

	if restarts, err := r.canaryRestarts(ctx, sr); err != nil {
		return ctrl.Result{}, err
	} else if restarts > sr.Spec.Analysis.MaxRestarts {
		r.beginRollback(sr, fmt.Sprintf("the new version crashed %d times before it was ready", restarts))
		return ctrl.Result{}, nil
	}
	if limit := sr.Spec.Timeouts.Startup.Duration; r.since(sr.Status.PhaseStartedAt) >= limit {
		r.beginRollback(sr, fmt.Sprintf("the new version was not ready after %s", limit))
		return ctrl.Result{}, nil
	}
	return ctrl.Result{RequeueAfter: pollInterval}, nil
}

// rejected tells a final "no" of the API server from an error that may pass.
func rejected(err error) bool {
	var status apierrors.APIStatus
	if !errors.As(err, &status) {
		return false
	}
	code := status.Status().Code
	return code == http.StatusBadRequest || code == http.StatusForbidden || code == http.StatusUnprocessableEntity
}

// shorten keeps long policy messages from filling the status.
func shorten(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return s
}

// progress applies the current traffic step, checks health and maybe moves on.
func (r *SafeReleaseReconciler) progress(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	st, spec := &sr.Status, &sr.Spec
	step, mirror := spec.Steps[st.CurrentStep], int32(0)
	place := fmt.Sprintf("at %d%% traffic", step.Weight)
	if mirroring(sr) {
		// Copied requests are step zero: judged like the others, but no user sees them.
		step, mirror, place = v1alpha1.Step{Wait: spec.Mirror.Wait}, spec.Mirror.Percent, "with copied requests"
	}
	interval := spec.Analysis.Interval.Duration

	if err := r.applyTraffic(ctx, sr, step.Weight, mirror); err != nil {
		return ctrl.Result{}, err
	}
	now := r.now()
	if started := measuredSince(sr); *started == nil {
		*started = &now
	}
	if st.StepStartedAt == nil {
		st.StepStartedAt = &now
	}

	// Pod changes also trigger a reconcile. Checks must not run faster because of that.
	if st.LastDecision != nil {
		if wait := interval - now.Sub(st.LastDecision.Time.Time); wait > 0 {
			return ctrl.Result{RequeueAfter: wait}, nil
		}
	}

	if restarts, err := r.canaryRestarts(ctx, sr); err != nil {
		return ctrl.Result{}, err
	} else if restarts > spec.Analysis.MaxRestarts {
		reason := fmt.Sprintf("the new version restarted %d times", restarts)
		st.LastDecision = &v1alpha1.Decision{Time: now, Result: string(analysis.Fail), Reason: reason}
		r.beginRollback(sr, reason)
		return ctrl.Result{}, nil
	}

	// The canary Service name is reused, so never look at data from before this release.
	window := min(spec.Analysis.Window.Duration, now.Sub((*measuredSince(sr)).Time))
	if window < minWindow {
		return ctrl.Result{RequeueAfter: minWindow - window}, nil
	}

	canary, stable, err := r.measure(ctx, sr, step.Weight, window, now.Time)
	var result analysis.Result
	var reason string
	if err == nil {
		result, reason, err = r.judge(ctx, sr, stable, canary, now.Time)
	}
	if err != nil {
		return r.pause(ctx, sr, now, err)
	}
	if st.Phase == v1alpha1.PhasePaused {
		// Nobody was watching during the outage, so this step starts again.
		r.setPhase(sr, v1alpha1.PhaseProgressing)
		st.StepStartedAt = &now
		st.StepChecks = 0
	} else {
		st.StepChecks++
	}

	st.LastDecision = &v1alpha1.Decision{Time: now, Result: string(result), Reason: reason, Canary: toStatus(&canary), Stable: toStatus(stable)}
	decisions.WithLabelValues(spec.AppName, string(result)).Inc()

	switch result {
	case analysis.Fail:
		st.WaitingForDataSince = nil
		st.ConsecutiveFailures++
		if st.ConsecutiveFailures >= spec.Analysis.FailureThreshold {
			r.beginRollback(sr, place+": "+reason)
			return ctrl.Result{}, nil
		}
	case analysis.NotEnoughData:
		if st.WaitingForDataSince == nil {
			st.WaitingForDataSince = &now
		}
		if limit := spec.Timeouts.InsufficientData.Duration; now.Sub(st.WaitingForDataSince.Time) >= limit {
			r.beginRollback(sr, fmt.Sprintf("not enough traffic after %s: %s", limit, reason))
			return ctrl.Result{}, nil
		}
	case analysis.Pass:
		st.WaitingForDataSince = nil
		st.ConsecutiveFailures = 0
		if now.Sub(st.StepStartedAt.Time) < step.Wait.Duration {
			break
		}
		if mirroring(sr) {
			// The next pass stops the copying and starts the first real step.
			st.MirrorFinishedAt = &now
			st.StepStartedAt = nil
			st.StepChecks = 0
			return ctrl.Result{RequeueAfter: time.Millisecond}, nil
		}
		if int(st.CurrentStep) == len(spec.Steps)-1 {
			r.setPhase(sr, v1alpha1.PhasePromoting)
			return ctrl.Result{}, nil
		}
		// Save the new step first. The next pass moves the traffic.
		st.CurrentStep++
		st.StepStartedAt = nil
		st.StepChecks = 0
		return ctrl.Result{RequeueAfter: time.Millisecond}, nil
	}
	return ctrl.Result{RequeueAfter: interval}, nil
}

// mirroring reports whether the new version still gets only copied requests.
func mirroring(sr *v1alpha1.SafeRelease) bool {
	return sr.Spec.Mirror != nil && sr.Status.MirrorFinishedAt == nil
}

// measuredSince is where the time is kept from which requests may be counted.
func measuredSince(sr *v1alpha1.SafeRelease) **metav1.MicroTime {
	if mirroring(sr) {
		return &sr.Status.MirrorStartedAt
	}
	return &sr.Status.TrafficStartedAt
}

func (r *SafeReleaseReconciler) canaryHealth(ctx context.Context, sr *v1alpha1.SafeRelease, window time.Duration, at time.Time) (analysis.Health, error) {
	if mirroring(sr) {
		return r.Metrics.Mirrored(ctx, sr.Namespace, sr.Spec.RouteName, window, at)
	}
	return r.Metrics.Health(ctx, sr.Namespace, canaryKey(sr).Name, window, at)
}

// measure reads both versions over the same window. stable is nil when it gets no traffic.
func (r *SafeReleaseReconciler) measure(ctx context.Context, sr *v1alpha1.SafeRelease, weight int32, window time.Duration, at time.Time) (analysis.Health, *analysis.Health, error) {
	canary, err := r.canaryHealth(ctx, sr, window, at)
	if err != nil || weight == 100 {
		return canary, nil, err
	}
	stable, err := r.Metrics.Health(ctx, sr.Namespace, stableKey(sr).Name, window, at)
	return canary, &stable, err
}

// pause holds the traffic where it is while health is unknown.
func (r *SafeReleaseReconciler) pause(ctx context.Context, sr *v1alpha1.SafeRelease, now metav1.MicroTime, cause error) (ctrl.Result, error) {
	logf.FromContext(ctx).Info("Metrics are unavailable", "cause", cause.Error())
	st := &sr.Status
	st.LastDecision = &v1alpha1.Decision{Time: now, Result: "MetricsUnavailable", Reason: cause.Error()}
	decisions.WithLabelValues(sr.Spec.AppName, "MetricsUnavailable").Inc()
	if st.Phase != v1alpha1.PhasePaused {
		r.setPhase(sr, v1alpha1.PhasePaused)
	} else if limit := sr.Spec.Timeouts.MetricsUnavailable.Duration; r.since(st.PhaseStartedAt) >= limit {
		r.beginRollback(sr, fmt.Sprintf("metrics were unavailable for %s", limit))
		return ctrl.Result{}, nil
	}
	return ctrl.Result{RequeueAfter: sr.Spec.Analysis.Interval.Duration}, nil
}

// promote updates stable while the canary serves everyone, then swaps back.
func (r *SafeReleaseReconciler) promote(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	stable, err := r.ensureStableImage(ctx, sr, sr.Spec.Image)
	if err != nil {
		return ctrl.Result{}, err
	}
	if sr.Status.TrafficRestoredAt == nil && !ready(stable) {
		if limit := sr.Spec.Timeouts.Startup.Duration; r.since(sr.Status.PhaseStartedAt) >= limit {
			r.beginRollback(sr, fmt.Sprintf("the stable Deployment was not updated after %s", limit))
			return ctrl.Result{}, nil
		}
		return ctrl.Result{RequeueAfter: pollInterval}, nil
	}
	return r.returnTraffic(ctx, sr, v1alpha1.PhaseSucceeded)
}

// rollBack sends all users to the old version before anything else.
func (r *SafeReleaseReconciler) rollBack(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	stable, err := r.ensureStableImage(ctx, sr, sr.Status.StableImage)
	if err != nil {
		return ctrl.Result{}, err
	}
	// Normally stable never changed and traffic moves at once. Only a failure
	// during promotion has to wait for the old version to come back.
	if stable.Status.ObservedGeneration < stable.Generation ||
		stable.Status.Replicas != stable.Status.UpdatedReplicas ||
		(sr.Status.CanaryWeight == 100 && stable.Status.AvailableReplicas == 0) {
		return ctrl.Result{RequeueAfter: pollInterval}, nil
	}
	outcome := v1alpha1.PhaseRolledBack
	if sr.Status.Superseded {
		outcome = v1alpha1.PhaseSuperseded
	}
	return r.returnTraffic(ctx, sr, outcome)
}

// returnTraffic gives stable 100%, lets open requests end, then removes the canary.
func (r *SafeReleaseReconciler) returnTraffic(ctx context.Context, sr *v1alpha1.SafeRelease, outcome v1alpha1.Phase) (ctrl.Result, error) {
	if err := r.applyTraffic(ctx, sr, 0, 0); err != nil {
		return ctrl.Result{}, err
	}
	if sr.Status.TrafficRestoredAt == nil {
		now := r.now()
		sr.Status.TrafficRestoredAt = &now
	}
	if wait := drainTime - r.since(sr.Status.TrafficRestoredAt); wait > 0 {
		return ctrl.Result{RequeueAfter: wait}, nil
	}
	canary := &appsv1.Deployment{}
	if err := r.Get(ctx, canaryKey(sr), canary); client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, err
	} else if err == nil && metav1.IsControlledBy(canary, sr) {
		if err := r.Delete(ctx, canary); client.IgnoreNotFound(err) != nil {
			return ctrl.Result{}, err
		}
	}
	r.finish(sr, outcome, sr.Status.Reason)
	return ctrl.Result{}, nil
}

// notify sends the webhook. It runs last, so a broken receiver cannot delay a rollback.
func (r *SafeReleaseReconciler) notify(ctx context.Context, sr *v1alpha1.SafeRelease) (ctrl.Result, error) {
	st := &sr.Status
	if sr.Spec.WebhookSecretRef == nil || !sr.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}
	if st.Notification == nil {
		st.Notification = &v1alpha1.Notification{}
	}
	n := st.Notification
	if n.Sent || n.Attempts >= maxWebhookAttempts {
		return ctrl.Result{}, nil
	}
	backoff := time.Duration(1<<n.Attempts-1) * 2 * time.Second // 0, 2, 6, 14, 30, 62 seconds after the end
	if wait := backoff - r.since(st.FinishedAt); wait > 0 {
		return ctrl.Result{RequeueAfter: wait}, nil
	}
	n.Attempts++
	n.LastError = ""
	if err := r.sendWebhook(ctx, sr); err != nil {
		n.LastError = err.Error()
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	n.Sent = true
	return ctrl.Result{}, nil
}

func (r *SafeReleaseReconciler) sendWebhook(ctx context.Context, sr *v1alpha1.SafeRelease) error {
	secret := &corev1.Secret{}
	key := types.NamespacedName{Namespace: sr.Namespace, Name: sr.Spec.WebhookSecretRef.Name}
	if err := r.Secrets.Get(ctx, key, secret); err != nil {
		return fmt.Errorf("reading the webhook Secret: %w", err)
	}
	trafficStartedAt := ""
	if t := sr.Status.TrafficStartedAt; t != nil {
		trafficStartedAt = t.UTC().Format(time.RFC3339)
	}
	return notify.Send(ctx, r.HTTP, string(secret.Data["url"]), notify.Message{
		ID:          string(sr.UID),
		Release:     sr.Name,
		App:         sr.Spec.AppName,
		Outcome:     string(sr.Status.Phase),
		Reason:      sr.Status.Reason,
		Image:       sr.Spec.Image,
		StableImage: sr.Status.StableImage,
		Namespace:   sr.Namespace,

		CreatedAt:        sr.CreationTimestamp.UTC().Format(time.RFC3339),
		TrafficStartedAt: trafficStartedAt,
		FinishedAt:       sr.Status.FinishedAt.UTC().Format(time.RFC3339),
	})
}

// supersede applies the rule for two releases of one app: the newest wins.
func (r *SafeReleaseReconciler) supersede(sr *v1alpha1.SafeRelease, by string) {
	reason := "replaced by the newer release " + by
	if sr.Status.Phase == "" || sr.Status.Phase == v1alpha1.PhasePending {
		r.finish(sr, v1alpha1.PhaseSuperseded, reason)
		return
	}
	sr.Status.Superseded = true
	r.beginRollback(sr, reason)
}

func (r *SafeReleaseReconciler) beginRollback(sr *v1alpha1.SafeRelease, reason string) {
	now := r.now()
	sr.Status.Reason = reason
	sr.Status.RollbackDecidedAt = &now
	sr.Status.TrafficRestoredAt = nil
	r.setPhase(sr, v1alpha1.PhaseRollingBack)
}

func (r *SafeReleaseReconciler) finish(sr *v1alpha1.SafeRelease, phase v1alpha1.Phase, reason string) {
	r.setPhase(sr, phase)
	sr.Status.Reason = reason
	sr.Status.FinishedAt = sr.Status.PhaseStartedAt
}

func (r *SafeReleaseReconciler) setPhase(sr *v1alpha1.SafeRelease, phase v1alpha1.Phase) {
	now := r.now()
	sr.Status.Phase = phase
	sr.Status.PhaseStartedAt = &now
}

// announce logs a saved phase change, records an event and counts the outcome.
func (r *SafeReleaseReconciler) announce(ctx context.Context, sr *v1alpha1.SafeRelease, from v1alpha1.Phase) {
	st := &sr.Status
	logf.FromContext(ctx).Info("Phase changed", "from", from, "to", st.Phase, "canaryWeight", st.CanaryWeight, "reason", st.Reason)
	kind := corev1.EventTypeNormal
	if st.Phase == v1alpha1.PhaseRollingBack || st.Phase == v1alpha1.PhasePaused || st.Phase == v1alpha1.PhaseFailed {
		kind = corev1.EventTypeWarning
	}
	note := "Release is " + string(st.Phase)
	if st.Reason != "" {
		note += ": " + st.Reason
	}
	r.Recorder.Eventf(sr, nil, kind, string(st.Phase), "Release", "%s", note)
	if st.Phase.Finished() {
		countFinished(sr)
	}
}

func (r *SafeReleaseReconciler) applyTraffic(ctx context.Context, sr *v1alpha1.SafeRelease, weight, mirrorPercent int32) error {
	if err := r.setRoute(ctx, sr, weight, mirrorPercent); err != nil {
		return fmt.Errorf("sending %d%% to the canary: %w", weight, err)
	}
	sr.Status.CanaryWeight = weight
	return nil
}

func (r *SafeReleaseReconciler) ensureStableImage(ctx context.Context, sr *v1alpha1.SafeRelease, image string) (*appsv1.Deployment, error) {
	stable := &appsv1.Deployment{}
	if err := r.Get(ctx, stableKey(sr), stable); err != nil {
		return nil, err
	}
	container := &stable.Spec.Template.Spec.Containers[0]
	if container.Image == image {
		return stable, nil
	}
	container.Image = image
	return stable, r.Update(ctx, stable)
}

// canaryRestarts counts restarts of the pods that run this release.
func (r *SafeReleaseReconciler) canaryRestarts(ctx context.Context, sr *v1alpha1.SafeRelease) (int32, error) {
	pods := &corev1.PodList{}
	if err := r.List(ctx, pods, client.InNamespace(sr.Namespace), client.MatchingLabels{releaseLabel: string(sr.UID)}); err != nil {
		return 0, err
	}
	var restarts int32
	for i := range pods.Items {
		for _, c := range pods.Items[i].Status.ContainerStatuses {
			restarts += c.RestartCount
		}
	}
	return restarts, nil
}

// activeReleases returns the other unfinished releases of the same app.
func (r *SafeReleaseReconciler) activeReleases(ctx context.Context, sr *v1alpha1.SafeRelease) ([]v1alpha1.SafeRelease, error) {
	list := &v1alpha1.SafeReleaseList{}
	if err := r.List(ctx, list, client.InNamespace(sr.Namespace)); err != nil {
		return nil, err
	}
	var active []v1alpha1.SafeRelease
	for _, other := range list.Items {
		if other.UID != sr.UID && other.Spec.AppName == sr.Spec.AppName && !other.Status.Phase.Finished() {
			active = append(active, other)
		}
	}
	return active, nil
}

// newer uses the name to break a tie, because creation times only have seconds.
func newer(a, b *v1alpha1.SafeRelease) bool {
	if a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.Name > b.Name
	}
	return a.CreationTimestamp.After(b.CreationTimestamp.Time)
}

func (r *SafeReleaseReconciler) now() metav1.MicroTime { return metav1.NewMicroTime(r.Now()) }

func (r *SafeReleaseReconciler) since(t *metav1.MicroTime) time.Duration {
	if t == nil {
		return 0
	}
	return r.Now().Sub(t.Time)
}

// SetupWithManager sets up the controller with the Manager.
func (r *SafeReleaseReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// A new release must wake up the active one at once, so that it gives way.
	wakeSameApp := func(ctx context.Context, obj client.Object) []reconcile.Request {
		sr, ok := obj.(*v1alpha1.SafeRelease)
		if !ok {
			return nil
		}
		others, err := r.activeReleases(ctx, sr)
		if err != nil {
			logf.FromContext(ctx).Error(err, "Could not list releases")
		}
		var requests []reconcile.Request
		for i := range others {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&others[i])})
		}
		return requests
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.SafeRelease{}).
		Owns(&appsv1.Deployment{}).
		Watches(&v1alpha1.SafeRelease{}, handler.EnqueueRequestsFromMapFunc(wakeSameApp)).
		Named("saferelease").
		Complete(r)
}
