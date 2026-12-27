// Package traffic changes how an HTTPRoute splits requests.
package traffic

import (
	"fmt"
	"slices"

	"k8s.io/apimachinery/pkg/api/equality"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// SetCanaryWeight sends canaryWeight percent to the canary Service and the
// rest to stable. It reports whether the route changed.
func SetCanaryWeight(route *gatewayv1.HTTPRoute, stable, canary string, canaryWeight int32) (bool, error) {
	found, changed := false, false
	for i := range route.Spec.Rules {
		refs := route.Spec.Rules[i].BackendRefs
		var s, c *gatewayv1.HTTPBackendRef
		for j := range refs {
			switch string(refs[j].Name) {
			case stable:
				s = &refs[j]
			case canary:
				c = &refs[j]
			}
		}
		if s == nil || c == nil {
			continue
		}
		found = true
		changed = set(s, 100-canaryWeight) || changed
		changed = set(c, canaryWeight) || changed
	}
	if !found {
		return false, fmt.Errorf("HTTPRoute %s has no rule with both %s and %s", route.Name, stable, canary)
	}
	return changed, nil
}

// SetMirror copies percent of the read-only requests to the canary Service.
// 0 removes the copying. It reports whether the route changed.
//
// It puts a copy of the traffic rule in front, limited to GET and HEAD, so all
// other requests keep using the original rule and are never copied.
func SetMirror(route *gatewayv1.HTTPRoute, stable, canary string, percent int32) bool {
	var rules []gatewayv1.HTTPRouteRule
	for _, rule := range route.Spec.Rules {
		if !mirrorsTo(rule, canary) {
			rules = append(rules, rule)
		}
	}
	if percent > 0 {
		var mirrors []gatewayv1.HTTPRouteRule
		for _, rule := range rules {
			if !splits(rule, stable, canary) {
				continue
			}
			if mirror := mirrorRule(rule, canary, percent); len(mirror.Matches) > 0 {
				mirrors = append(mirrors, mirror)
			}
		}
		rules = append(mirrors, rules...)
	}
	if equality.Semantic.DeepEqual(route.Spec.Rules, rules) {
		return false
	}
	route.Spec.Rules = rules
	return true
}

func mirrorRule(rule gatewayv1.HTTPRouteRule, canary string, percent int32) gatewayv1.HTTPRouteRule {
	mirror := *rule.DeepCopy()
	mirror.Name = nil // rule names must be unique
	matches := mirror.Matches
	if len(matches) == 0 {
		matches = []gatewayv1.HTTPRouteMatch{{}}
	}
	mirror.Matches = nil
	for _, match := range matches {
		for _, method := range []gatewayv1.HTTPMethod{gatewayv1.HTTPMethodGet, gatewayv1.HTTPMethodHead} {
			if match.Method == nil || *match.Method == method {
				m := *match.DeepCopy()
				m.Method = &method
				mirror.Matches = append(mirror.Matches, m)
			}
		}
	}
	var target gatewayv1.BackendObjectReference
	for _, ref := range rule.BackendRefs {
		if string(ref.Name) == canary {
			target = ref.BackendObjectReference
		}
	}
	mirror.Filters = append(mirror.Filters, gatewayv1.HTTPRouteFilter{
		Type: gatewayv1.HTTPRouteFilterRequestMirror,
		RequestMirror: &gatewayv1.HTTPRequestMirrorFilter{
			BackendRef: target,
			Percent:    &percent,
		},
	})
	return mirror
}

func mirrorsTo(rule gatewayv1.HTTPRouteRule, canary string) bool {
	return slices.ContainsFunc(rule.Filters, func(f gatewayv1.HTTPRouteFilter) bool {
		return f.RequestMirror != nil && string(f.RequestMirror.BackendRef.Name) == canary
	})
}

func splits(rule gatewayv1.HTTPRouteRule, stable, canary string) bool {
	has := func(name string) bool {
		return slices.ContainsFunc(rule.BackendRefs, func(r gatewayv1.HTTPBackendRef) bool { return string(r.Name) == name })
	}
	return has(stable) && has(canary)
}

func set(ref *gatewayv1.HTTPBackendRef, weight int32) bool {
	if ref.Weight != nil && *ref.Weight == weight {
		return false
	}
	ref.Weight = &weight
	return true
}
