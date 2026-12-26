package traffic

import (
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func rule(names ...string) gatewayv1.HTTPRouteRule {
	var r gatewayv1.HTTPRouteRule
	for _, n := range names {
		var ref gatewayv1.HTTPBackendRef
		ref.Name = gatewayv1.ObjectName(n)
		r.BackendRefs = append(r.BackendRefs, ref)
	}
	return r
}

func TestSetCanaryWeight(t *testing.T) {
	route := &gatewayv1.HTTPRoute{}
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{rule("other"), rule("app-stable", "app-canary")}

	changed, err := SetCanaryWeight(route, "app-stable", "app-canary", 25)
	if err != nil || !changed {
		t.Fatalf("first call = %v, %v; want true, nil", changed, err)
	}
	refs := route.Spec.Rules[1].BackendRefs
	if *refs[0].Weight != 75 || *refs[1].Weight != 25 {
		t.Errorf("weights = %d, %d; want 75, 25", *refs[0].Weight, *refs[1].Weight)
	}
	if route.Spec.Rules[0].BackendRefs[0].Weight != nil {
		t.Error("an unrelated rule was changed")
	}

	if changed, err = SetCanaryWeight(route, "app-stable", "app-canary", 25); changed || err != nil {
		t.Errorf("second call = %v, %v; want false, nil", changed, err)
	}
}

func TestSetCanaryWeightWrongRoute(t *testing.T) {
	route := &gatewayv1.HTTPRoute{}
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{rule("app-stable")}
	if _, err := SetCanaryWeight(route, "app-stable", "app-canary", 5); err == nil {
		t.Error("error = nil; want an error because the canary is missing")
	}
}
