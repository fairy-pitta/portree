#!/usr/bin/env bash
# Preflight for the Homebrew tap token used by GoReleaser's `brews` step.
#
# GoReleaser pushes the formula to fairy-pitta/homebrew-tap with
# HOMEBREW_TAP_GITHUB_TOKEN. When that token is missing or expired the whole
# release run fails late with a bare "401 Bad credentials", even though the
# GitHub Release and binaries were published fine (see issue #34).
#
# This script checks the token up front and writes `skip=homebrew` to
# $GITHUB_OUTPUT when it is unusable, so the release can still publish the
# binaries; the workflow then fails at the end with an actionable message.
set -euo pipefail

TAP_REPO="${TAP_REPO:-fairy-pitta/homebrew-tap}"
out="${GITHUB_OUTPUT:-/dev/stdout}"

fail() {
  echo "::error title=Homebrew tap token unusable::$1 The Homebrew formula will NOT be updated. Create a fine-grained PAT with 'Contents: Read and write' on ${TAP_REPO}, then run: gh secret set HOMEBREW_TAP_GITHUB_TOKEN -R fairy-pitta/portree"
  echo "skip=homebrew" >>"$out"
  echo "reason=$1" >>"$out"
  exit 0
}

if [ -z "${HOMEBREW_TAP_GITHUB_TOKEN:-}" ]; then
  fail "Secret HOMEBREW_TAP_GITHUB_TOKEN is not set."
fi

body="$(mktemp)"
code="$(curl -sS -o "$body" -w '%{http_code}' \
  -H "Authorization: Bearer ${HOMEBREW_TAP_GITHUB_TOKEN}" \
  -H "Accept: application/vnd.github+json" \
  "https://api.github.com/repos/${TAP_REPO}" || echo 000)"

case "$code" in
  200) ;;
  401) fail "HOMEBREW_TAP_GITHUB_TOKEN was rejected (401 Bad credentials): it is expired or revoked." ;;
  403|404) fail "HOMEBREW_TAP_GITHUB_TOKEN cannot access ${TAP_REPO} (HTTP ${code})." ;;
  *)
    # Network hiccup or GitHub outage: do not skip, let GoReleaser try.
    echo "::warning::Could not verify HOMEBREW_TAP_GITHUB_TOKEN (HTTP ${code}); continuing."
    ;;
esac

# Best-effort write check. Classic PATs report the user's permissions here;
# fine-grained PATs scoped to the repo report push=true only with write access.
if [ "$code" = "200" ] && grep -q '"push": *false' "$body"; then
  fail "HOMEBREW_TAP_GITHUB_TOKEN has no write (push) access to ${TAP_REPO}."
fi

echo "skip=" >>"$out"
echo "HOMEBREW_TAP_GITHUB_TOKEN OK for ${TAP_REPO}."
