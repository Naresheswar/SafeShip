package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"safeship.dev/controller/api/v1alpha1"
	"safeship.dev/controller/internal/analysis"
)

// These tests use a real Kubernetes API server, but no other controllers run.
// The harness plays the part of Kubernetes (pods become ready), Prometheus and time.

var k8s client.Client

func TestMain(m *testing.M) {
	ctrl.SetLogger(logr.Discard())
	os.Exit(func() int {
		must := func(err error) {
			if err != nil {
				panic(err)
			}
		}
		must(gatewayv1.Install(scheme.Scheme))
		must(v1alpha1.AddToScheme(scheme.Scheme))
		dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "sigs.k8s.io/gateway-api").Output()
		must(err)
		env := &envtest.Environment{
			ErrorIfCRDPathMissing: true,
			CRDDirectoryPaths: []string{
				filepath.Join("..", "..", "config", "crd", "bases"),
				filepath.Join(strings.TrimSpace(string(dir)), "config", "crd", "standard", "gateway.networking.k8s.io_httproutes.yaml"),
			},
		}
		cfg, err := env.Start()
		must(err)
		defer func() { _ = env.Stop() }()
		k8s, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
		must(err)
		return m.Run()
	}())
}

const oldImage = "registry/app@sha256:0000000000000000000000000000000000000000000000000000000000000000"

func image(digit string) string { return "registry/app@sha256:" + strings.Repeat(digit, 64) }

var (
	healthy = analysis.Health{Requests: 1000, Errors: 5, P95Ms: 30}
	failing = analysis.Health{Requests: 1000, Errors: 100, P95Ms: 30}
)

type harness struct {
	t        *testing.T
	ctx      context.Context
	ns       string
	clock    time.Time
	broken   map[string]bool // images whose pods never become ready
	canary   func(weight int32) (analysis.Health, error)
	mirrored func() analysis.Health // what copied requests show
	hook     string                 // webhook URL
}

// Health implements metrics.Source.
func (h *harness) Health(_ context.Context, _, service string, _ time.Duration, _ time.Time) (analysis.Health, error) {
	if service == "app-stable" {
		return healthy, nil
	}
	return h.canary(h.weight())
}

// Mirrored implements metrics.MirrorSource.
func (h *harness) Mirrored(context.Context, string, string, time.Duration, time.Time) (analysis.Health, error) {
	if !h.copying() {
		return analysis.Health{}, errors.New("asked for copied requests, but nothing is copied")
	}
	return h.mirrored(), nil
}

// copying reports whether the route copies requests to the canary.
func (h *harness) copying() bool {
	h.t.Helper()
	route := &gatewayv1.HTTPRoute{}
	h.must(k8s.Get(h.ctx, types.NamespacedName{Namespace: h.ns, Name: "app"}, route))
	return len(route.Spec.Rules) == 2 && len(route.Spec.Rules[0].Filters) == 1
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, ctx: context.Background(), clock: time.Now().Truncate(time.Second), broken: map[string]bool{},
		canary: func(int32) (analysis.Health, error) { return healthy, nil }}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "test-"}}
	h.must(k8s.Create(h.ctx, ns))
	h.ns = ns.Name

	labels := map[string]string{"app": "app", "track": "stable"}
	replicas := int32(2)
	h.must(k8s.Create(h.ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: "app-stable"},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: oldImage}}}}},
	}))
	ref := func(name string, weight int32) (r gatewayv1.HTTPBackendRef) {
		port := gatewayv1.PortNumber(80)
		r.Name, r.Port, r.Weight = gatewayv1.ObjectName(name), &port, &weight
		return r
	}
	route := &gatewayv1.HTTPRoute{ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: "app"}}
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{{BackendRefs: []gatewayv1.HTTPBackendRef{ref("app-stable", 100), ref("app-canary", 0)}}}
	h.must(k8s.Create(h.ctx, route))
	return h
}

func (h *harness) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) release(name, img string) *v1alpha1.SafeRelease {
	wait := metav1.Duration{Duration: time.Minute}
	return &v1alpha1.SafeRelease{
		ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: name},
		Spec: v1alpha1.SafeReleaseSpec{AppName: "app", Image: img, RouteName: "app",
			Steps:    []v1alpha1.Step{{Weight: 5, Wait: wait}, {Weight: 25, Wait: wait}, {Weight: 50, Wait: wait}, {Weight: 100, Wait: wait}},
			Analysis: v1alpha1.Analysis{MaxErrorRatePercent: 5, MaxErrorRateIncreasePoints: 3, MaxP95IncreasePercent: 50, MaxRestarts: 1}},
	}
}

func (h *harness) start(name, img string) {
	h.t.Helper()
	h.must(k8s.Create(h.ctx, h.release(name, img)))
}

func (h *harness) get(name string) *v1alpha1.SafeRelease {
	h.t.Helper()
	sr := &v1alpha1.SafeRelease{}
	h.must(k8s.Get(h.ctx, types.NamespacedName{Namespace: h.ns, Name: name}, sr))
	return sr
}

func (h *harness) weight() int32 {
	h.t.Helper()
	route := &gatewayv1.HTTPRoute{}
	h.must(k8s.Get(h.ctx, types.NamespacedName{Namespace: h.ns, Name: "app"}, route))
	refs := route.Spec.Rules[0].BackendRefs
	if *refs[0].Weight+*refs[1].Weight != 100 {
		h.t.Fatalf("weights %d and %d do not add up to 100", *refs[0].Weight, *refs[1].Weight)
	}
	return *refs[1].Weight
}

func (h *harness) deployment(name string) *appsv1.Deployment {
	h.t.Helper()
	d := &appsv1.Deployment{}
	if err := k8s.Get(h.ctx, types.NamespacedName{Namespace: h.ns, Name: name}, d); apierrors.IsNotFound(err) {
		return nil
	} else if err != nil {
		h.t.Fatal(err)
	}
	return d
}

func (h *harness) stableImage() string {
	return h.deployment("app-stable").Spec.Template.Spec.Containers[0].Image
}

// playKubernetes makes pods ready, unless their image is broken.
func (h *harness) playKubernetes() {
	h.t.Helper()
	for _, name := range []string{"app-stable", "app-canary"} {
		d := h.deployment(name)
		if d == nil || d.DeletionTimestamp != nil {
			continue
		}
		n := *d.Spec.Replicas
		s := appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: n, UpdatedReplicas: n, ReadyReplicas: n, AvailableReplicas: n}
		if h.broken[d.Spec.Template.Spec.Containers[0].Image] {
			s.ReadyReplicas, s.AvailableReplicas = 0, 0
		}
		d.Status = s
		h.must(k8s.Status().Update(h.ctx, d))
	}
}

// reconcile runs one pass with a brand new reconciler. Every test therefore
// also proves that the controller can restart after any single pass.
func (h *harness) reconcile(name string) time.Duration {
	h.t.Helper()
	r := &SafeReleaseReconciler{Client: k8s, Secrets: k8s, Metrics: h, HTTP: http.DefaultClient,
		Recorder: events.NewFakeRecorder(100), Now: func() time.Time { return h.clock }}
	result, err := r.Reconcile(h.ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: h.ns, Name: name}})
	h.must(err)
	return result.RequeueAfter
}

// runUntil reconciles until done returns true, moving the clock as requested.
func (h *harness) runUntil(name string, done func(*v1alpha1.SafeRelease) bool) *v1alpha1.SafeRelease {
	h.t.Helper()
	for range 500 {
		h.playKubernetes()
		h.clock = h.clock.Add(max(h.reconcile(name), time.Millisecond))
		if sr := h.get(name); done(sr) {
			return sr
		}
	}
	h.t.Fatalf("release did not get there: %+v", h.get(name).Status)
	return nil
}

func in(phase v1alpha1.Phase) func(*v1alpha1.SafeRelease) bool {
	return func(sr *v1alpha1.SafeRelease) bool { return sr.Status.Phase == phase }
}

func finishedRelease(sr *v1alpha1.SafeRelease) bool { return sr.Status.Phase.Finished() }

// expectOld checks that users are back on the old version and the canary is gone.
func (h *harness) expectOld() {
	h.t.Helper()
	if w := h.weight(); w != 0 {
		h.t.Errorf("canary weight = %d; want 0", w)
	}
	if img := h.stableImage(); img != oldImage {
		h.t.Errorf("stable image = %s; want the old one", img)
	}
	if h.deployment("app-canary") != nil {
		h.t.Error("the canary Deployment still exists")
	}
}

func TestHealthyReleaseVisitsEveryStep(t *testing.T) {
	h := newHarness(t)
	h.start("r", image("1"))
	var seen []int32
	sr := h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool {
		if w := h.weight(); len(seen) == 0 || seen[len(seen)-1] != w {
			seen = append(seen, w)
		}
		return sr.Status.Phase.Finished()
	})
	if sr.Status.Phase != v1alpha1.PhaseSucceeded {
		t.Fatalf("phase = %s (%s); want Succeeded", sr.Status.Phase, sr.Status.Reason)
	}
	if got := fmt.Sprint(seen); got != "[0 5 25 50 100 0]" {
		t.Errorf("weights = %s; want [0 5 25 50 100 0]", got)
	}
	if h.stableImage() != image("1") || h.deployment("app-canary") != nil {
		t.Error("stable was not updated, or the canary was not removed")
	}
	if took := sr.Status.FinishedAt.Sub(sr.Status.StartedAt.Time); took < 4*time.Minute {
		t.Errorf("release took %s; want at least the 4 minutes of waiting", took)
	}
}

func TestCopiedRequestsComeBeforeUsers(t *testing.T) {
	for _, method := range []v1alpha1.Method{v1alpha1.MethodFixedLimits, v1alpha1.MethodErrorBudget, v1alpha1.MethodStatistical} {
		t.Run(string(method), func(t *testing.T) {
			h := newHarness(t)
			h.mirrored = func() analysis.Health { return healthy }
			sr := h.release("r", image("1"))
			sr.Spec.Analysis.Method = method
			sr.Spec.Mirror = &v1alpha1.Mirror{Wait: metav1.Duration{Duration: time.Minute}}
			h.must(k8s.Create(h.ctx, sr))
			copied := false
			sr = h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool {
				if h.copying() {
					copied = true
					if h.weight() != 0 {
						t.Error("requests were copied while users were served by the new version")
					}
				}
				return sr.Status.Phase.Finished()
			})
			if sr.Status.Phase != v1alpha1.PhaseSucceeded || !copied || h.copying() {
				t.Fatalf("phase %s (%s), copied %v, still copying %v", sr.Status.Phase, sr.Status.Reason, copied, h.copying())
			}
			if took := sr.Status.MirrorFinishedAt.Sub(sr.Status.MirrorStartedAt.Time); took < time.Minute {
				t.Errorf("requests were copied for %s; want at least a minute", took)
			}
			if sr.Status.TrafficStartedAt.Before(sr.Status.MirrorFinishedAt) {
				t.Error("users were sent to the new version too early")
			}
		})
	}
}

func TestBadCopiesNeverReachUsers(t *testing.T) {
	h := newHarness(t)
	h.mirrored = func() analysis.Health { return failing }
	sr := h.release("r", image("1"))
	sr.Spec.Mirror = &v1alpha1.Mirror{Wait: metav1.Duration{Duration: time.Minute}}
	h.must(k8s.Create(h.ctx, sr))
	sr = h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool {
		if h.weight() != 0 {
			t.Fatal("the bad version served users")
		}
		return sr.Status.Phase.Finished()
	})
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.HasPrefix(sr.Status.Reason, "with copied requests: ") || sr.Status.TrafficStartedAt != nil {
		t.Errorf("phase %s, reason %q, traffic started %v", sr.Status.Phase, sr.Status.Reason, sr.Status.TrafficStartedAt)
	}
	if h.copying() {
		t.Error("requests are still copied after the rollback")
	}
	h.expectOld()
}

func TestErrorsRollBack(t *testing.T) {
	h := newHarness(t)
	h.canary = func(int32) (analysis.Health, error) { return failing, nil }
	h.start("r", image("1"))
	sr := h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "error rate 10.0%") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	if sr.Status.ConsecutiveFailures != 2 {
		t.Errorf("failures = %d; want 2, the default threshold", sr.Status.ConsecutiveFailures)
	}
	if d := sr.Status.TrafficRestoredAt.Sub(sr.Status.RollbackDecidedAt.Time); d > time.Second {
		t.Errorf("traffic was restored %s after the decision", d)
	}
	h.expectOld()
}

func TestOneBadCheckIsForgiven(t *testing.T) {
	h := newHarness(t)
	checks := 0
	h.canary = func(int32) (analysis.Health, error) {
		if checks++; checks%2 == 0 {
			return failing, nil
		}
		return healthy, nil
	}
	h.start("r", image("1"))
	if sr := h.runUntil("r", finishedRelease); sr.Status.Phase != v1alpha1.PhaseSucceeded {
		t.Errorf("phase = %s (%s); want Succeeded", sr.Status.Phase, sr.Status.Reason)
	}
}

func TestVersionRefusedByKubernetes(t *testing.T) {
	h := newHarness(t)
	// A real admission policy, limited to this namespace, plays the part of Kyverno.
	deny := admissionv1.Deny
	policy := &admissionv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: h.ns},
		Spec: admissionv1.ValidatingAdmissionPolicySpec{
			MatchConstraints: &admissionv1.MatchResources{
				NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": h.ns}},
				ResourceRules: []admissionv1.NamedRuleWithOperations{{RuleWithOperations: admissionv1.RuleWithOperations{
					Operations: []admissionv1.OperationType{admissionv1.Create},
					Rule:       admissionv1.Rule{APIGroups: []string{"apps"}, APIVersions: []string{"v1"}, Resources: []string{"deployments"}}}}}},
			Validations: []admissionv1.Validation{{Expression: "false", Message: "the image is not signed"}}}}
	h.must(k8s.Create(h.ctx, policy))
	h.must(k8s.Create(h.ctx, &admissionv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: h.ns},
		Spec: admissionv1.ValidatingAdmissionPolicyBindingSpec{PolicyName: h.ns, ValidationActions: []admissionv1.ValidationAction{deny}}}))
	probe := func() error {
		labels := map[string]string{"app": "probe"}
		return k8s.Create(h.ctx, &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: "probe"},
			Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels},
				Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels},
					Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: oldImage}}}}}}, client.DryRunAll)
	}
	for start := time.Now(); probe() == nil; time.Sleep(100 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("the policy never became active")
		}
	}

	h.must(k8s.Create(h.ctx, h.release("r", image("1"))))
	sr := h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "the image is not signed") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
}

func TestDecisionMethods(t *testing.T) {
	// 4% errors: inside the fixed limits here, but eight times the 0.5% budget
	// and clearly worse than stable for the statistical test.
	four := analysis.Health{Requests: 1000, Errors: 40, P95Ms: 30}
	slow := analysis.Health{Requests: 1000, Errors: 5, P95Ms: 300}
	tests := []struct {
		name   string
		method v1alpha1.Method
		canary analysis.Health
		want   v1alpha1.Phase
		reason string
	}{
		{"fixed limits accept 4%", v1alpha1.MethodFixedLimits, four, v1alpha1.PhaseSucceeded, ""},
		{"error budget rejects 4%", v1alpha1.MethodErrorBudget, four, v1alpha1.PhaseRolledBack, "burns 8.0 times too fast"},
		{"statistical rejects 4%", v1alpha1.MethodStatistical, four, v1alpha1.PhaseRolledBack, "not explained by luck"},
		{"error budget accepts healthy", v1alpha1.MethodErrorBudget, healthy, v1alpha1.PhaseSucceeded, ""},
		{"statistical accepts healthy", v1alpha1.MethodStatistical, healthy, v1alpha1.PhaseSucceeded, ""},
		{"error budget still checks time", v1alpha1.MethodErrorBudget, slow, v1alpha1.PhaseRolledBack, "p95"},
		{"statistical still checks time", v1alpha1.MethodStatistical, slow, v1alpha1.PhaseRolledBack, "p95"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.canary = func(int32) (analysis.Health, error) { return tt.canary, nil }
			sr := h.release("r", image("1"))
			sr.Spec.Analysis.Method = tt.method
			sr.Spec.Analysis.MaxErrorRateIncreasePoints = 5
			h.must(k8s.Create(h.ctx, sr))
			sr = h.runUntil("r", finishedRelease)
			if sr.Status.Phase != tt.want || !strings.Contains(sr.Status.Reason, tt.reason) {
				t.Errorf("phase = %s, reason = %q; want %s with %q", sr.Status.Phase, sr.Status.Reason, tt.want, tt.reason)
			}
		})
	}
}

func TestFaultAtHighTraffic(t *testing.T) {
	h := newHarness(t)
	h.canary = func(weight int32) (analysis.Health, error) {
		if weight >= 50 {
			return failing, nil
		}
		return healthy, nil
	}
	h.start("r", image("1"))
	sr := h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.HasPrefix(sr.Status.Reason, "at 50% traffic") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	h.expectOld()
}

func TestBrokenImageNeverGetsTraffic(t *testing.T) {
	h := newHarness(t)
	h.broken[image("1")] = true
	h.start("r", image("1"))
	sr := h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool {
		if h.weight() != 0 {
			t.Fatal("a broken version got traffic")
		}
		return sr.Status.Phase.Finished()
	})
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "not ready after 2m0s") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	h.expectOld()
}

func TestRestartingPodsRollBack(t *testing.T) {
	h := newHarness(t)
	h.start("r", image("1"))
	sr := h.runUntil("r", in(v1alpha1.PhaseProgressing))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: "p", Labels: map[string]string{releaseLabel: string(sr.UID)}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: image("1")}}},
	}
	h.must(k8s.Create(h.ctx, pod))
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", RestartCount: 2}}
	h.must(k8s.Status().Update(h.ctx, pod))
	sr = h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "restarted 2 times") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	h.expectOld()
}

func TestPrometheusOutagePausesThenContinues(t *testing.T) {
	h := newHarness(t)
	h.start("r", image("1"))
	h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool { return h.weight() == 25 && sr.Status.StepStartedAt != nil })

	h.canary = func(int32) (analysis.Health, error) { return analysis.Health{}, errors.New("prometheus is down") }
	h.runUntil("r", in(v1alpha1.PhasePaused))
	outage := h.clock
	for h.clock.Sub(outage) < 3*time.Minute {
		h.clock = h.clock.Add(max(h.reconcile("r"), time.Millisecond))
		if h.weight() != 25 {
			t.Fatal("traffic moved while Prometheus was down")
		}
	}

	h.canary = func(int32) (analysis.Health, error) { return healthy, nil }
	back := h.clock
	h.runUntil("r", func(*v1alpha1.SafeRelease) bool { return h.weight() == 50 })
	if waited := h.clock.Sub(back); waited < time.Minute {
		t.Errorf("moved on %s after the outage; want a full new wait of 1m", waited)
	}
	if sr := h.runUntil("r", finishedRelease); sr.Status.Phase != v1alpha1.PhaseSucceeded {
		t.Errorf("phase = %s; want Succeeded", sr.Status.Phase)
	}
}

func TestLongPrometheusOutageRollsBack(t *testing.T) {
	h := newHarness(t)
	h.canary = func(int32) (analysis.Health, error) { return analysis.Health{}, errors.New("prometheus is down") }
	h.start("r", image("1"))
	sr := h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "metrics were unavailable") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	h.expectOld()
}

func TestTooLittleTrafficWaitsThenStops(t *testing.T) {
	h := newHarness(t)
	h.canary = func(int32) (analysis.Health, error) { return analysis.Health{Requests: 3}, nil }
	h.start("r", image("1"))
	sr := h.runUntil("r", finishedRelease)
	if sr.Status.Phase != v1alpha1.PhaseRolledBack || !strings.Contains(sr.Status.Reason, "not enough traffic after 5m0s") {
		t.Errorf("phase = %s, reason = %q", sr.Status.Phase, sr.Status.Reason)
	}
	if sr.Status.CurrentStep != 0 {
		t.Errorf("step = %d; want 0", sr.Status.CurrentStep)
	}
	h.expectOld()
}

func TestNewestReleaseWins(t *testing.T) {
	h := newHarness(t)
	h.start("a", image("1"))
	h.runUntil("a", func(*v1alpha1.SafeRelease) bool { return h.weight() == 25 })
	time.Sleep(1100 * time.Millisecond) // creation times have a resolution of one second
	h.start("b", image("2"))

	h.reconcile("b")
	if p := h.get("b").Status.Phase; p != v1alpha1.PhasePending {
		t.Errorf("b = %s while a is active; want Pending", p)
	}
	a := h.runUntil("a", finishedRelease)
	if a.Status.Phase != v1alpha1.PhaseSuperseded || !strings.Contains(a.Status.Reason, "newer release b") {
		t.Errorf("a = %s, %q; want Superseded by b", a.Status.Phase, a.Status.Reason)
	}
	h.expectOld()
	if b := h.runUntil("b", finishedRelease); b.Status.Phase != v1alpha1.PhaseSucceeded || b.Status.StableImage != oldImage {
		t.Errorf("b = %s from %s; want Succeeded from the old image", b.Status.Phase, b.Status.StableImage)
	}
}

func TestPromotionFailureRestoresOldVersion(t *testing.T) {
	h := newHarness(t)
	h.start("r", image("1"))
	h.runUntil("r", in(v1alpha1.PhasePromoting))
	h.broken[image("1")] = true
	h.runUntil("r", in(v1alpha1.PhaseRollingBack))
	if h.weight() != 100 {
		t.Error("traffic went to stable before the old version was back")
	}
	if sr := h.runUntil("r", finishedRelease); sr.Status.Phase != v1alpha1.PhaseRolledBack {
		t.Errorf("phase = %s; want RolledBack", sr.Status.Phase)
	}
	h.expectOld()
}

func TestDeletingAnActiveReleaseRestoresTraffic(t *testing.T) {
	h := newHarness(t)
	h.start("r", image("1"))
	sr := h.runUntil("r", func(*v1alpha1.SafeRelease) bool { return h.weight() == 50 })
	h.must(k8s.Delete(h.ctx, sr))
	for range 50 {
		h.playKubernetes()
		h.clock = h.clock.Add(max(h.reconcile("r"), time.Millisecond))
	}
	if err := k8s.Get(h.ctx, client.ObjectKeyFromObject(sr), sr); !apierrors.IsNotFound(err) {
		t.Errorf("release still exists: %v, phase %s", err, sr.Status.Phase)
	}
	h.expectOld()
}

func TestUnmanagedCanaryIsNotTouched(t *testing.T) {
	h := newHarness(t)
	d := h.deployment("app-stable")
	d.ObjectMeta = metav1.ObjectMeta{Namespace: h.ns, Name: "app-canary"}
	h.must(k8s.Create(h.ctx, d))
	h.start("r", image("1"))
	if sr := h.runUntil("r", finishedRelease); sr.Status.Phase != v1alpha1.PhaseFailed {
		t.Errorf("phase = %s; want Failed", sr.Status.Phase)
	}
	if h.deployment("app-canary") == nil {
		t.Error("SafeShip deleted a Deployment that it did not create")
	}
}

func TestWebhook(t *testing.T) {
	h := newHarness(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls++; calls == 1 {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	h.must(k8s.Create(h.ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: h.ns, Name: "hook"}, StringData: map[string]string{"url": server.URL}}))
	h.canary = func(int32) (analysis.Health, error) { return failing, nil }
	sr := h.release("r", image("1"))
	sr.Spec.WebhookSecretRef = &v1alpha1.SecretRef{Name: "hook"}
	h.must(k8s.Create(h.ctx, sr))
	h.runUntil("r", func(sr *v1alpha1.SafeRelease) bool {
		return sr.Status.Notification != nil && sr.Status.Notification.Sent
	})
	for range 5 {
		h.reconcile("r")
	}
	if calls != 2 {
		t.Errorf("webhook was called %d times; want 2 (one failure, one success)", calls)
	}
}

func TestInvalidReleasesAreRejected(t *testing.T) {
	h := newHarness(t)
	step := func(weights ...int32) (s []v1alpha1.Step) {
		for _, w := range weights {
			s = append(s, v1alpha1.Step{Weight: w})
		}
		return s
	}
	tests := map[string]func(*v1alpha1.SafeRelease){
		"latest tag":         func(sr *v1alpha1.SafeRelease) { sr.Spec.Image = "registry/app:latest" },
		"no digest":          func(sr *v1alpha1.SafeRelease) { sr.Spec.Image = "registry/app:v1" },
		"no steps":           func(sr *v1alpha1.SafeRelease) { sr.Spec.Steps = nil },
		"does not reach 100": func(sr *v1alpha1.SafeRelease) { sr.Spec.Steps = step(5, 50) },
		"goes down":          func(sr *v1alpha1.SafeRelease) { sr.Spec.Steps = step(50, 5, 100) },
		"interval too short": func(sr *v1alpha1.SafeRelease) { sr.Spec.Analysis.Interval.Duration = time.Millisecond },
		"repeats":            func(sr *v1alpha1.SafeRelease) { sr.Spec.Steps = step(5, 5, 100) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			sr := h.release("bad", image("1"))
			change(sr)
			if err := k8s.Create(h.ctx, sr); !apierrors.IsInvalid(err) {
				t.Errorf("error = %v; want Invalid", err)
			}
		})
	}
	h.start("ok", image("1"))
	if a := h.get("ok").Spec.Analysis; a.Interval.Duration != 10*time.Second || a.Window.Duration != time.Minute || a.MinRequests != 100 {
		t.Errorf("defaults were not applied: %+v", a)
	}
	sr := h.get("ok")
	sr.Spec.Image = image("2")
	if err := k8s.Update(h.ctx, sr); !apierrors.IsInvalid(err) {
		t.Errorf("changing the spec: error = %v; want Invalid", err)
	}
}
