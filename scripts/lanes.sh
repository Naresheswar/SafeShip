# Used by other scripts: extra copies of the app, each with its own controller.
controller=$(kubectl -n safeship-system get deployment safeship -o jsonpath='{.spec.template.spec.containers[0].image}')

lane_up() {
  sed "s|name: demo\$|name: $1|" deploy/namespaces.yaml | kubectl apply -f - >/dev/null
  helm upgrade --install demo-app charts/demo-app -n "$1" --set initialImage="$(cat .images/v1)",hostname="$1.safeship.test" >/dev/null
  helm upgrade --install "safeship-$1" charts/safeship -n safeship-system --skip-crds \
    --set image="$controller",targetNamespace="$1",reporter.enabled=false >/dev/null
}
lane_ready() {
  kubectl -n "$1" rollout status deployment/demo-app-stable --timeout=180s
  kubectl -n safeship-system rollout status "deployment/safeship-$1" --timeout=120s
}
lane_down() {
  # The lane's controller must still run here: it releases each SafeRelease for deletion.
  kubectl -n "$1" delete safereleases --all --wait=true --timeout=120s
  helm uninstall "safeship-$1" -n safeship-system
  kubectl delete namespace "$1" --wait=false
}
