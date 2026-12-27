package controller

import (
	"context"
	"maps"
	"math"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"safeship.dev/controller/api/v1alpha1"
	"safeship.dev/controller/internal/analysis"
	"safeship.dev/controller/internal/traffic"
)

const (
	trackLabel   = "track"
	releaseLabel = "safeship.dev/release-uid"
)

func stableKey(sr *v1alpha1.SafeRelease) types.NamespacedName {
	return types.NamespacedName{Namespace: sr.Namespace, Name: sr.Spec.AppName + "-stable"}
}

func canaryKey(sr *v1alpha1.SafeRelease) types.NamespacedName {
	return types.NamespacedName{Namespace: sr.Namespace, Name: sr.Spec.AppName + "-canary"}
}

// canaryFrom copies stable, so the only difference between them is the image.
func canaryFrom(stable *appsv1.Deployment, sr *v1alpha1.SafeRelease) *appsv1.Deployment {
	spec := stable.Spec.DeepCopy()
	selector := maps.Clone(spec.Selector.MatchLabels)
	selector[trackLabel] = "canary"
	spec.Selector = &metav1.LabelSelector{MatchLabels: selector}
	labels := maps.Clone(spec.Template.Labels)
	labels[trackLabel] = "canary"
	labels[releaseLabel] = string(sr.UID)
	spec.Template.Labels = labels
	spec.Template.Spec.Containers[0].Image = sr.Spec.Image
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: canaryKey(sr).Name, Namespace: sr.Namespace, Labels: selector},
		Spec:       *spec,
	}
}

// ready means that every pod runs the current template and can serve traffic.
func ready(d *appsv1.Deployment) bool {
	want := int32(1)
	if d.Spec.Replicas != nil {
		want = *d.Spec.Replicas
	}
	s := d.Status
	return s.ObservedGeneration >= d.Generation && s.UpdatedReplicas == want && s.Replicas == want && s.AvailableReplicas == want
}

func (r *SafeReleaseReconciler) setRoute(ctx context.Context, sr *v1alpha1.SafeRelease, weight, mirrorPercent int32) error {
	route := &gatewayv1.HTTPRoute{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: sr.Namespace, Name: sr.Spec.RouteName}, route); err != nil {
		return err
	}
	mirrored := traffic.SetMirror(route, stableKey(sr).Name, canaryKey(sr).Name, mirrorPercent)
	changed, err := traffic.SetCanaryWeight(route, stableKey(sr).Name, canaryKey(sr).Name, weight)
	if err != nil || !changed && !mirrored {
		return err
	}
	return r.Update(ctx, route)
}

func limits(a v1alpha1.Analysis) analysis.Limits {
	return analysis.Limits{
		MinRequests:                float64(a.MinRequests),
		MaxErrorRatePercent:        float64(a.MaxErrorRatePercent),
		MaxErrorRateIncreasePoints: float64(a.MaxErrorRateIncreasePoints),
		MaxP95Ms:                   float64(a.MaxP95Ms),
		MaxP95IncreasePercent:      float64(a.MaxP95IncreasePercent),
	}
}

func toStatus(h *analysis.Health) *v1alpha1.VersionHealth {
	if h == nil {
		return nil
	}
	v := &v1alpha1.VersionHealth{
		Requests:         int64(math.Round(h.Requests)),
		ErrorRatePercent: strconv.FormatFloat(h.ErrorRatePercent(), 'f', 2, 64),
	}
	if !math.IsNaN(h.P95Ms) {
		v.P95Ms = int64(math.Round(h.P95Ms))
	}
	return v
}
