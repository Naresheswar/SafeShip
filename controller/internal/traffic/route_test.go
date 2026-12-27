package traffic

import (
	"reflect"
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

func TestSetMirrorCopiesOnlyReadRequests(t *testing.T) {
	post := gatewayv1.HTTPMethodPost
	path := "/shop"
	any, write := gatewayv1.HTTPRouteMatch{Path: &gatewayv1.HTTPPathMatch{Value: &path}}, gatewayv1.HTTPRouteMatch{Method: &post}
	managed := rule("app-stable", "app-canary")
	managed.Matches = []gatewayv1.HTTPRouteMatch{any, write}
	route := &gatewayv1.HTTPRoute{}
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{rule("other"), managed}
	original := route.DeepCopy()

	if !SetMirror(route, "app-stable", "app-canary", 50) || len(route.Spec.Rules) != 3 {
		t.Fatalf("got %d rules; want 3", len(route.Spec.Rules))
	}
	mirror := route.Spec.Rules[0]
	if f := mirror.Filters[0].RequestMirror; f.BackendRef.Name != "app-canary" || *f.Percent != 50 {
		t.Errorf("mirror filter = %+v", f)
	}
	if len(mirror.Matches) != 2 {
		t.Fatalf("got %d matches; want GET and HEAD", len(mirror.Matches))
	}
	for i, want := range []gatewayv1.HTTPMethod{"GET", "HEAD"} {
		if m := mirror.Matches[i]; *m.Method != want || *m.Path.Value != path {
			t.Errorf("match %d = %s %s; want %s %s", i, *m.Method, *m.Path.Value, want, path)
		}
	}
	if SetMirror(route, "app-stable", "app-canary", 50) {
		t.Error("the second call changed the route again")
	}
	if !SetMirror(route, "app-stable", "app-canary", 0) || !reflect.DeepEqual(route.Spec.Rules, original.Spec.Rules) {
		t.Error("removing the mirror did not restore the original rules")
	}
}

func TestSetMirrorWithoutReadRequests(t *testing.T) {
	post := gatewayv1.HTTPMethodPost
	managed := rule("app-stable", "app-canary")
	managed.Matches = []gatewayv1.HTTPRouteMatch{{Method: &post}}
	route := &gatewayv1.HTTPRoute{}
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{managed}
	if SetMirror(route, "app-stable", "app-canary", 100) {
		t.Error("a rule that only accepts POST was mirrored")
	}
}
