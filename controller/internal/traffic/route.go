// Package traffic changes how an HTTPRoute splits requests.
package traffic

import (
	"fmt"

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

func set(ref *gatewayv1.HTTPBackendRef, weight int32) bool {
	if ref.Weight != nil && *ref.Weight == weight {
		return false
	}
	ref.Weight = &weight
	return true
}
