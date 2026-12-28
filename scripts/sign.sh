#!/usr/bin/env bash
# Signs images of the local registry with a key that never leaves this computer.
# The pipeline signs without a key instead (see .github/workflows/release.yml).
# Usage: sign.sh image@sha256:... [...]
set -euo pipefail
dir="${XDG_CONFIG_HOME:-$HOME/.config}/safeship"
export COSIGN_PASSWORD="" # the key file is protected by its permissions
if [ ! -f "$dir/cosign.key" ]; then
  mkdir -p "$dir" && chmod 700 "$dir"
  (cd "$dir" && umask 077 && cosign generate-key-pair >/dev/null 2>&1)
fi
for image in "$@"; do
  # Local images are private, so nothing is written to the public signature log.
  # Kyverno 1.20 reads the new signature format only over TLS, which this registry lacks.
  cosign sign --yes --key "$dir/cosign.key" --use-signing-config=false --tlog-upload=false --new-bundle-format=false \
    "${image/#registry.local:5000/localhost:5001}" >/dev/null 2>&1 || { echo "Signing failed: $image" >&2; exit 1; }
done
