#!/usr/bin/env bash
# Prints owner/name of the GitHub repository.
echo "${GITHUB_REPOSITORY:-$(git -C "$(dirname "$0")" config --get remote.origin.url | sed -E 's|.*github.com[:/]||; s|\.git$||')}"
