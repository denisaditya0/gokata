#!/usr/bin/env bash
# Build both images, run a suite by ref with no pre-built binary, and check the
# API and web console. Requires Docker Compose and curl; no suite dependencies.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tmp="$(mktemp -d)"
compose=(docker compose -f "$root/deploy/compose.yml")

cleanup() {
  "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT

mkdir -p "$tmp/suite"
cp -R "$root/testdata/container-suite/." "$tmp/suite/"
(
  cd "$tmp/suite"
  git init -q
  git config user.email smoke@example.com
  git config user.name smoke
  git add -A
  git commit -q -m fixture
)
sha="$(git -C "$tmp/suite" rev-parse HEAD)"

export SUITE_DIR="$tmp/suite"
"${compose[@]}" up -d --build

ready=0
for _ in $(seq 1 60); do
  probe="$(curl -fsS http://127.0.0.1:8080/v1/suite 2>/dev/null || true)"
  case "$probe" in
    *"suiteVersion"*) ready=1; break ;;
  esac
  sleep 2
done
if [ "$ready" -ne 1 ]; then
  echo "smoke: API did not become ready" >&2
  exit 1
fi

body="$(printf '{"ref":"%s","mode":"scan"}' "$sha")"
run_id="$(curl -fsS -X POST -H 'Content-Type: application/json' \
  -d "$body" http://127.0.0.1:8080/v1/runs |
  sed -n 's/.*"runId":"\([^"]*\)".*/\1/p')"
if [ -z "$run_id" ]; then
  echo "smoke: POST /v1/runs returned no runId" >&2
  exit 1
fi

status=""
for _ in $(seq 1 90); do
  status="$(curl -fsS "http://127.0.0.1:8080/v1/runs/$run_id" |
    sed -n 's/.*"status":"\([^"]*\)".*/\1/p')"
  case "$status" in
    passed | failed | error | cancelled | timed_out) break ;;
  esac
  sleep 2
done
if [ "$status" != passed ]; then
  echo "smoke: run $run_id ended as $status" >&2
  exit 1
fi

run_json="$(curl -fsS "http://127.0.0.1:8080/v1/runs/$run_id")"
case "$run_json" in
  *"$sha"*) ;;
  *) echo "smoke: run did not record the full SHA" >&2; exit 1 ;;
esac

curl -fsS "http://127.0.0.1:8080/v1/runs/$run_id/report?format=html" | grep -q 'smoke'

history="$(curl -fsS "http://127.0.0.1:8080/v1/runs/$run_id/history")"
case "$history" in
  *suite_start*suite_end*) ;;
  *) echo "smoke: runner-owned suite boundaries missing" >&2; exit 1 ;;
esac
for page in / /runs "/runs/$run_id" /trend /flakes /scenarios; do
  html="$(curl -fsS "http://127.0.0.1:8081$page")"
  case "$html" in
    *"<script"*) echo "smoke: script in web page $page" >&2; exit 1 ;;
  esac
done

detail="$(curl -fsS "http://127.0.0.1:8081/runs/$run_id")"
case "$detail" in
  *"$run_id"*) ;;
  *) echo "smoke: run detail page missing the run id" >&2; exit 1 ;;
esac
case "$detail" in
  *"format=html"*) ;;
  *) echo "smoke: run detail page missing the report link" >&2; exit 1 ;;
esac
listing="$(curl -fsS "http://127.0.0.1:8081/runs?limit=200")"
case "$listing" in
  *"$run_id"*) ;;
  *) echo "smoke: runs page missing the run" >&2; exit 1 ;;
esac

echo "container smoke passed: $run_id at $sha"
