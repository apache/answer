#!/bin/sh
# Licensed to the Apache Software Foundation (ASF) under one
# or more contributor license agreements.  See the NOTICE file
# distributed with this work for additional information
# regarding copyright ownership.  The ASF licenses this file
# to you under the Apache License, Version 2.0 (the
# "License"); you may not use this file except in compliance
# with the License.  You may obtain a copy of the License at
#
#   http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing,
# software distributed under the License is distributed on an
# "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
# KIND, either express or implied.  See the License for the
# specific language governing permissions and limitations
# under the License.

set -eu

cd "$(dirname "$0")"
database=${1:-all}
case "$database" in
  all) databases="sqlite3 mysql postgres" ;;
  sqlite3|mysql|postgres) databases="$database" ;;
  *) echo "Usage: $0 [all|sqlite3|mysql|postgres]" >&2; exit 2 ;;
esac

docker compose version >/dev/null
output=${E2E_OUTPUT_DIR:-"$(pwd)/artifacts"}
mkdir -p "$output"
output=$(cd "$output" && pwd)
project=""
run_output=""
test_container=""
compose() { docker compose -p "$project" -f compose.yaml --profile "$E2E_DATABASE" "$@"; }
collect() {
  [ -n "$run_output" ] || return 0
  compose logs --no-color > "$run_output/containers.log" 2>&1 || true
  if [ -n "$test_container" ]; then
    docker cp "$test_container:/tests/test-results/." "$run_output/test-results" >/dev/null 2>&1 || true
    docker cp "$test_container:/tests/playwright-report/." "$run_output/playwright-report" >/dev/null 2>&1 || true
  fi
}
cleanup() {
  status=$?
  trap - EXIT INT TERM
  if [ -n "$project" ]; then
    collect
    compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Build the checked-out application, never a released Answer image.
export E2E_DATABASE=sqlite3
project="answer-e2e-$$-build"
compose build answer tests
project=""

for E2E_DATABASE in $databases; do
  export E2E_DATABASE
  project="answer-e2e-$$-$E2E_DATABASE"
  mkdir -p "$output/$E2E_DATABASE"
  run_output=$(mktemp -d "$output/$E2E_DATABASE/run.XXXXXX")
  mkdir -p "$run_output/test-results" "$run_output/playwright-report"
  test_container="$project-tests"
  echo "E2E backend: $E2E_DATABASE; reports: $run_output"
  if [ "$E2E_DATABASE" = sqlite3 ]; then
    compose up -d --wait --wait-timeout 240 answer
  else
    compose up -d --wait --wait-timeout 240 answer "$E2E_DATABASE"
  fi
  status=0
  compose run --name "$test_container" tests || status=$?
  collect
  compose down --volumes --remove-orphans
  project=""
  run_output=""
  test_container=""
  if [ "$status" -ne 0 ]; then exit "$status"; fi
done
