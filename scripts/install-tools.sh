#!/usr/bin/env bash
# Installs pinned versions of the SafeShip tools into ~/.local/bin.
# Needs no administrator password. Every file is checked against the
# checksum published by its project before it is installed.
set -euo pipefail

KIND=v0.33.0
KUBECTL=v1.37.0
HELM=v4.3.3
K6=v2.4.0
KUBEBUILDER=v4.16.0
TERRAFORM=1.17.3
COSIGN=v3.1.7

bin="$HOME/.local/bin"
mkdir -p "$bin"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"

# fetch URL FILE CHECKSUM_URL
# The checksum file is either a bare hash or lines of "hash  filename".
fetch() {
  local url=$1 file=$2 sums=$3 want
  echo "Downloading $file"
  curl -fsSL --retry 3 -o "$file" "$url"
  curl -fsSL --retry 3 -o sums "$sums"
  want=$(awk -v f="$file" 'NF == 1 {print $1; exit} {sub(/^\*/, "", $2)} $2 == f {print $1; exit}' sums)
  [ -n "$want" ] || { echo "No checksum found for $file" >&2; exit 1; }
  echo "$want  $file" | sha256sum -c -
}

gh=https://github.com

fetch "$gh/kubernetes-sigs/kind/releases/download/$KIND/kind-linux-amd64" kind-linux-amd64 \
  "$gh/kubernetes-sigs/kind/releases/download/$KIND/kind-linux-amd64.sha256sum"
install -m 755 kind-linux-amd64 "$bin/kind"

fetch "https://dl.k8s.io/release/$KUBECTL/bin/linux/amd64/kubectl" kubectl \
  "https://dl.k8s.io/release/$KUBECTL/bin/linux/amd64/kubectl.sha256"
install -m 755 kubectl "$bin/kubectl"

f=helm-$HELM-linux-amd64.tar.gz
fetch "https://get.helm.sh/$f" "$f" "https://get.helm.sh/$f.sha256sum"
tar -xzf "$f" && install -m 755 linux-amd64/helm "$bin/helm"

f=k6-$K6-linux-amd64.tar.gz
fetch "$gh/grafana/k6/releases/download/$K6/$f" "$f" \
  "$gh/grafana/k6/releases/download/$K6/k6-$K6-checksums.txt"
tar -xzf "$f" && install -m 755 "k6-$K6-linux-amd64/k6" "$bin/k6"

fetch "$gh/kubernetes-sigs/kubebuilder/releases/download/$KUBEBUILDER/kubebuilder_linux_amd64" kubebuilder_linux_amd64 \
  "$gh/kubernetes-sigs/kubebuilder/releases/download/$KUBEBUILDER/checksums.txt"
install -m 755 kubebuilder_linux_amd64 "$bin/kubebuilder"

f=terraform_${TERRAFORM}_linux_amd64.zip
fetch "https://releases.hashicorp.com/terraform/$TERRAFORM/$f" "$f" \
  "https://releases.hashicorp.com/terraform/$TERRAFORM/terraform_${TERRAFORM}_SHA256SUMS"
unzip -q "$f" terraform && install -m 755 terraform "$bin/terraform"

fetch "$gh/sigstore/cosign/releases/download/$COSIGN/cosign-linux-amd64" cosign-linux-amd64 \
  "$gh/sigstore/cosign/releases/download/$COSIGN/cosign_checksums.txt"
install -m 755 cosign-linux-amd64 "$bin/cosign"

echo "Installed in $bin"
