#!/usr/bin/env bash
# Run an allow-listed workload through the running backend and export its CSV.
#
# Usage:
#   experiments/scripts/run_backend_experiment.sh <workload> <durationSec> [params-json]
#
# Examples:
#   experiments/scripts/run_backend_experiment.sh cpu 20 '{"workers":2}'
#   experiments/scripts/run_backend_experiment.sh memory 20 '{"mb":256,"mbPerSec":32}'
#   experiments/scripts/run_backend_experiment.sh io 15 '{"mb":64}'
#   experiments/scripts/run_backend_experiment.sh fork 15 '{"rate":25}'
#
# Requires: curl, jq, and a running server (default http://127.0.0.1:8080).
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
WORKLOAD="${1:?usage: $0 <cpu|memory|io|fork> <durationSec> [params-json]}"
DURATION="${2:?duration in seconds required}"
PARAMS="${3:-}"
if [ -z "$PARAMS" ]; then PARAMS='{}'; fi
NAME="${NAME:-${WORKLOAD}-experiment}"
SCENARIO="${SCENARIO:-manual}"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
OUTDIR="$ROOT/experiments/results"
mkdir -p "$OUTDIR"

payload=$(jq -n \
  --arg name "$NAME" \
  --arg scenario "$SCENARIO" \
  --arg workload "$WORKLOAD" \
  --argjson duration "$DURATION" \
  --argjson params "$PARAMS" \
  '{name:$name, scenario:$scenario, workload:$workload, durationSec:$duration, parameters:$params}')

echo "Starting $WORKLOAD for ${DURATION}s via $BASE_URL ..."
id=$(curl -sf -X POST "$BASE_URL/api/v1/experiments/run" \
  -H 'Content-Type: application/json' -d "$payload" | jq -r '.id')
echo "experiment id=$id"

while true; do
  sleep 1
  finished=$(curl -sf "$BASE_URL/api/v1/experiments/$id" | jq -r '.finished')
  [ "$finished" = "true" ] && break
done

echo "Finished. Summary:"
curl -sf "$BASE_URL/api/v1/experiments/$id" | jq '{id,name,samples,notes,results}'

out="$OUTDIR/backend-experiment-${id}-${WORKLOAD}-$(date +%Y%m%d-%H%M%S).csv"
curl -sf "$BASE_URL/api/v1/experiments/$id/export.csv" > "$out"
echo "CSV saved to $out"
