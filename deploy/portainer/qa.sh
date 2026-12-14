#!/usr/bin/env bash
set -euo pipefail
umask 077

ROOT_DIR=/root/deploy/clarin
SOURCE_DIR=$ROOT_DIR/qa/manual-source
cpu_args=()
if [[ ${1:-} == --limitar-cpu ]]; then
  shift
  : "${CLARIN_GUARD_STATE_DIR:?Set the active CPU guard directory for --limitar-cpu}"
  python3 "$ROOT_DIR/ops/cpu_guard_balanced_20261207.py" --state-dir "$CLARIN_GUARD_STATE_DIR" status >/dev/null
  cpu_args=(--cpus .2)
fi
case "${1:-}" in
  --turnstile)
    qa_script=widget-smoke.mjs
    qa_mounts=()
    qa_args=()
    ;;
  '')
    qa_script=browser-smoke.mjs
    qa_mounts=(--mount "type=bind,source=$ROOT_DIR/config/validation.env,target=/run/clarin.env,readonly" --mount "type=bind,source=$ROOT_DIR/logs,target=/reports")
    qa_args=(--env-file /run/clarin.env --report /reports/browser-smoke.json)
    ;;
  *) exit 2 ;;
esac
install -d -m 0700 "$ROOT_DIR/qa-tools"
cp "$SOURCE_DIR/package.json" "$SOURCE_DIR/package-lock.json" "$ROOT_DIR/qa-tools/"
if docker container inspect clarin-browser-qa >/dev/null 2>&1; then
  echo 'A browser verification container already exists; inspect it before retrying.' >&2
  exit 1
fi
# Reuse the application image. Chromium and QA dependencies live only in this
# disposable container and the dedicated temporary tooling directory.
docker run --rm --pull=never --name clarin-browser-qa \
  --label com.clarin.validation.qa=true \
  --cgroup-parent clarinbuild.slice "${cpu_args[@]}" \
  --memory 1536m --memory-swap 1536m --shm-size 256m \
  --user 0:0 --network clarin-proxy --entrypoint sh \
  --env PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 \
  --env CLARIN_PLAYWRIGHT_MODULE=/qa-tools/node_modules/playwright/index.mjs \
  --mount "type=bind,source=$ROOT_DIR/qa-tools,target=/qa-tools" \
  --mount "type=bind,source=$SOURCE_DIR/deploy/portainer/$qa_script,target=/qa/check.mjs,readonly" \
  "${qa_mounts[@]}" \
  "clarin-validation/frontend:${CLARIN_IMAGE_TAG:-4d280332}" -c '
    set -eu
    apk add --no-cache chromium ca-certificates
    cd /qa-tools
    npm ci --include=dev --ignore-scripts --no-audit --no-fund
    export CHROMIUM_EXECUTABLE_PATH="$(command -v chromium-browser || command -v chromium)"
    exec node /qa/check.mjs "$@"
  ' sh "${qa_args[@]}"
