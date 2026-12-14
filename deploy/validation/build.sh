#!/usr/bin/env bash
set -euo pipefail
umask 077

SOURCE_DIR=/root/deploy/clarin/qa/manual-source
WORK_DIR=/root/deploy/clarin/build-contexts
LOG_DIR=/root/deploy/clarin/logs
ARTIFACT_DIR=/root/deploy/clarin/build-artifacts
GUARD_SCRIPT=${CLARIN_GUARD_SCRIPT:-/root/deploy/clarin/ops/cpu_guard.py}
DAEMON_LIMITS_SCRIPT=${CLARIN_DAEMON_LIMITS_SCRIPT:-/root/deploy/clarin/ops/daemon_limits.py}
IMAGE_TAG=${CLARIN_IMAGE_TAG:-4d280332}
COMPILE_BUDGET=${CLARIN_COMPILE_BUDGET:-20}
BUILDER=${CLARIN_BUILDER:-clarin-validation}
BUILDKIT_CONTAINER=clarin-validation-buildkit
BUILDKIT_VOLUME=clarin_validation_buildkit_state
BUILDKIT_SOCKET_DIR=/root/deploy/clarin/buildkit-socket
BUILDKIT_IMAGE=${CLARIN_BUILDKIT_IMAGE:-moby/buildkit:buildx-stable-1}
APP_ORIGIN=https://clarin.naperu.cloud
RELEASE_ROOT=${CLARIN_RELEASE_ROOT:-}
LIMIT_CPU=0
if [[ ${1:-} == --limitar-cpu ]]; then LIMIT_CPU=1; shift; fi
PRODUCTION=0
if [[ -n "${CLARIN_RELEASE_JOB:-}" || "${CLARIN_PRODUCTION_MONITOR:-}" == 1 ]]; then
  [[ -n "$RELEASE_ROOT" && -n "${CLARIN_RELEASE_JOB:-}" && "${CLARIN_PRODUCTION_MONITOR:-}" == 1 ]] || exit 2
  [[ "$LIMIT_CPU" == 0 && -n "${CLARIN_GUARD_STATE_DIR:-}" ]] || exit 2
  [[ "${CLARIN_GUARD_STATE_DIR##*/}" == "cpu-manual-$CLARIN_RELEASE_JOB" ]] || exit 2
  PRODUCTION=1
fi
if [[ "$LIMIT_CPU" == 1 ]]; then
  : "${CLARIN_GUARD_STATE_DIR:?Set CLARIN_GUARD_STATE_DIR to the active CPU monitor for --limitar-cpu}"
fi
RECIPE_ROOT=$SOURCE_DIR/deploy/validation
IMAGE_PREFIX=clarin-validation
BUILDER_OWNED=
BUILDX_CREATED=
BUILDKIT_BUNDLE=
BUILDKIT_WRAPPER=/root/deploy/clarin/qa-tools/mcp-events-20261205/runtime/task-thp-exec
BUILD_LABELS=()
ONLY=all
if [[ ${1:-} == --only && $# == 2 ]]; then ONLY=$2; elif [[ $# != 0 ]]; then echo 'Usage: build.sh [--limitar-cpu] [--only backend|frontend|codex-bridge|offline-signer]' >&2; exit 2; fi
case "$ONLY" in all|backend|frontend|codex-bridge|offline-signer) ;; *) echo 'Unsupported image' >&2; exit 2 ;; esac
[[ "$IMAGE_TAG" =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$ ]] || exit 2
[[ "$BUILDER" =~ ^clarin-validation[-a-zA-Z0-9]*$ ]] || exit 2
if [[ -n "$RELEASE_ROOT" ]]; then
  [[ "$RELEASE_ROOT" =~ ^/root/deploy/clarin/releases/manual/[a-zA-Z0-9_.-]+$ &&
      "${RELEASE_ROOT##*/}" != . && "${RELEASE_ROOT##*/}" != .. ]] || exit 2
  [[ "$ONLY" != all && -n "${CLARIN_IMAGE_TAG:-}" && "$IMAGE_TAG" != latest ]] || exit 2
  [[ "$BUILDKIT_IMAGE" =~ ^([a-z0-9][a-z0-9./:_-]*@)?sha256:[a-f0-9]{64}$ ]] || exit 2
  SOURCE_DIR=$RELEASE_ROOT/source
  LOG_DIR=$RELEASE_ROOT/logs
  ARTIFACT_DIR=$RELEASE_ROOT/artifacts
  IMAGE_PREFIX=clarin-release
  HELPER_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
  RECIPE_ROOT=${CLARIN_RECIPE_ROOT:-$HELPER_DIR}
  if [[ "$LIMIT_CPU" == 1 ]]; then
    COMPILE_BUDGET=${CLARIN_COMPILE_BUDGET:-60}
    [[ "$COMPILE_BUDGET" =~ ^([5-9]|[1-5][0-9]|60)$ ]] || exit 2
    GUARD_SCRIPT=${CLARIN_GUARD_SCRIPT:-/root/deploy/clarin/ops/cpu_guard_balanced_20261207.py}
    [[ $(sha256sum "$GUARD_SCRIPT" | cut -d' ' -f1) == af1218a16e8d4a0504d27f8d96f0469596837bb5a64f14ce2e38f24ae1daed5b ]] || exit 1
  fi
  grep -q '^0::/clarinbuild.slice/' /proc/self/cgroup || exit 1
  BUILDER=clarin-validation-manual
  BUILDKIT_CONTAINER=$BUILDER-buildkit
  BUILDKIT_VOLUME=clarin_manual_buildkit_state
  BUILDKIT_SOCKET_DIR=/root/deploy/clarin/manual-buildkit-socket
  BUILDKIT_BUNDLE=${CLARIN_BUILDKIT_BUNDLE:-}
  INPUT_ARGS=("$RELEASE_ROOT" "$RECIPE_ROOT" "$ONLY")
  if [[ -n "$BUILDKIT_BUNDLE" ]]; then
    [[ "$BUILDKIT_IMAGE" == sha256:* ]] || exit 2
    INPUT_ARGS+=(--bundle "$BUILDKIT_BUNDLE" --wrapper "$BUILDKIT_WRAPPER")
  fi
  # No operational Python module, Dockerfile or builder config comes from the PR.
  cd /
else
  [[ "${CLARIN_QA_SOURCE_DIR-$SOURCE_DIR}" == "$SOURCE_DIR" && -d "$SOURCE_DIR" &&
      $(realpath -e -- "$SOURCE_DIR") == "$SOURCE_DIR" ]] || exit 2
  if [[ -n "${CLARIN_QA_RECIPE_ROOT:-}" ]]; then
    RECIPE_ROOT=$CLARIN_QA_RECIPE_ROOT
    [[ "$RECIPE_ROOT" =~ ^/root/deploy/clarin/ops/manual-[a-f0-9]{64}$ && -d "$RECIPE_ROOT" &&
        $(realpath -e -- "$RECIPE_ROOT") == "$RECIPE_ROOT" ]] || exit 2
  fi
  BUILDKIT_BUNDLE=${CLARIN_BUILDKIT_BUNDLE:-}
  if [[ -n "$BUILDKIT_BUNDLE" ]]; then
    [[ -n "${CLARIN_QA_RECIPE_ROOT:-}" && "$BUILDKIT_IMAGE" =~ ^sha256:[a-f0-9]{64}$ &&
        "$BUILDKIT_BUNDLE" == /root/deploy/clarin/qa-tools/mcp-events-build-9f4a24f/buildkit-v0.35.1 &&
        $(realpath -e -- "$RECIPE_ROOT/remote.py") == "$RECIPE_ROOT/remote.py" ]] || exit 2
  fi
  [[ -f "$RECIPE_ROOT/buildkitd.toml" &&
      $(realpath -e -- "$RECIPE_ROOT/buildkitd.toml") == "$RECIPE_ROOT/buildkitd.toml" ]] || exit 2
  if [[ "$LIMIT_CPU" == 1 ]]; then
    [[ "$COMPILE_BUDGET" =~ ^([5-9]|[1-5][0-9]|60)$ ]] || exit 2
  fi
fi
exec 9>/root/deploy/clarin/build.lock
flock -n 9 || { echo 'Another Clarin build is running' >&2; exit 75; }

guard() {
  if [[ -n "$RELEASE_ROOT" ]]; then
    [[ $(< /sys/fs/cgroup/clarinbuild.slice/memory.high) == 4294967296 ]] || return 1
  fi
  if [[ "$LIMIT_CPU" == 0 ]]; then
    [[ ! -e /sys/fs/cgroup/clarinbuild.slice/cpu.max || $(< /sys/fs/cgroup/clarinbuild.slice/cpu.max) == 'max '* ]] || return 1
    if [[ "$PRODUCTION" == 0 ]]; then return 0; fi
    python3 -B -c 'import sys; from pathlib import Path; sys.path.insert(0, sys.argv[1]); from release_guard import production_admit; production_admit(Path(sys.argv[2]))' \
      "$HELPER_DIR" "$CLARIN_GUARD_STATE_DIR"
    return
  fi
  python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" status >/dev/null
  if [[ -n "$RELEASE_ROOT" ]]; then
    python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" verify >/dev/null
  fi
}
guard
if [[ -n "$RELEASE_ROOT" ]]; then
  inputs=$(python3 -I -B "$HELPER_DIR/remote.py" check-build-inputs "${INPUT_ARGS[@]}")
  read -r REVISION SOURCE_HASH BUILD_VERSION RECIPE_HASH <<< "$inputs"
  BUILD_LABELS=(--label "org.opencontainers.image.revision=$REVISION"
                --label "io.clarin.source-sha256=$SOURCE_HASH"
                --label "io.clarin.build-recipe-sha256=$RECIPE_HASH")
  if [[ "$PRODUCTION" == 1 && "$ONLY" == backend ]]; then BUILD_LABELS+=(--build-arg CLARIN_PRODUCTION=1); fi
  if [[ "$ONLY" == backend ]]; then BUILD_LABELS+=(--build-arg "CLARIN_REVISION=$REVISION"); fi
  WORK_DIR=$(mktemp -d "$RELEASE_ROOT/contexts/$ONLY.XXXXXXXX")
else
  if [[ -n "$BUILDKIT_BUNDLE" ]]; then
    python3 -I -B "$RECIPE_ROOT/remote.py" check-bundle "$BUILDKIT_BUNDLE" "$BUILDKIT_WRAPPER"
  fi
  cd "$SOURCE_DIR"
  BUILD_VERSION=$(python3 -I -B -c 'import json; print(json.load(open("deployment-manifest.json"))["build_version"])')
fi
mkdir -p "$WORK_DIR" "$LOG_DIR"
[[ ! -L "$ARTIFACT_DIR" ]] || { echo 'Build artifact directory must not be a symlink' >&2; exit 1; }
install -d -m 0700 "$ARTIFACT_DIR"
if [[ "$LIMIT_CPU" == 1 ]]; then
  export GOMAXPROCS=1 GOFLAGS=-p=1
  BUILD_LABELS+=(--build-arg CLARIN_LIMIT_CPU=1)
fi
LAST_IMPORT_COMPLETED=0

# A budget reduction is acknowledged immediately. Every increase is accepted
# only by the live monitor after its complete valid low-CPU window. After an
# import, require a fresh minute before restarting a memory-intensive builder.
await_budget() {
  python3 - "$GUARD_SCRIPT" "$CLARIN_GUARD_STATE_DIR" "$1" "${2:-0}" <<'PY'
import json,os,pathlib,subprocess,sys,time
script,directory,target,since=sys.argv[1],pathlib.Path(sys.argv[2]),int(sys.argv[3]),float(sys.argv[4])
deadline=time.monotonic()+3600
announced=False
while time.monotonic()<deadline:
 state=json.loads((directory/'state.json').read_text())
 now=time.monotonic()
 balanced=bool(os.environ.get('CLARIN_RELEASE_ROOT') or state.get('preserve_work'))
 if not 0<=now-state['monotonic']<=(1.10 if balanced else 1.5):
  raise SystemExit('CPU measurement is stale; refusing new build/import work')
 if state['mode'] not in ('running','paused'):
  raise SystemExit('CPU guard has stopped this work')
 current=state['budget_one_core_percent']
 if balanced:
  if (not state.get("preserve_work") or not 1<=current<=60 or state.get("pause_threshold")!=55
      or state.get("stop_threshold")!=60 or not state.get("latest") or state["latest"]["cpu"]>=55):
   raise SystemExit("Unexpected release guard state")
  target=min(current,target)  # Never reverse a protective reduction.
 stable=state.get('stable_since')
 increasing=target>current
 fresh_import_window=target>5 and since>0
 ready=state['mode']=='running'
 if increasing or fresh_import_window:
  ready=ready and stable is not None and now-stable>=60
 if fresh_import_window:
  ready=ready and now-since>=60
 if not ready:
  if not announced:
   print('Waiting for a valid low-CPU window before the next phase.',flush=True);announced=True
  time.sleep(2);continue
 if current==target:
  print('CPU task budget confirmed: '+str(target)+'% of one core.',flush=True)
  raise SystemExit(0)
 result=subprocess.run([sys.executable,script,'--state-dir',str(directory),'budget','--percent',str(target)],capture_output=True,text=True)
 try:ack=json.loads(result.stdout)
 except (ValueError,TypeError):raise SystemExit('CPU budget request failed; refusing new work')
 if result.returncode==0 and ack.get('accepted') and ack.get('budget_one_core_percent')==target:
  print('CPU task budget applied: '+str(target)+'% of one core.',flush=True)
  raise SystemExit(0)
 if result.returncode!=75 or ack.get('reason') not in ('continuous_low_cpu_window_required','guard_not_running'):
  raise SystemExit('CPU monitor rejected the requested phase budget')
 time.sleep(2)
raise SystemExit('Timed out waiting for the CPU phase budget')
PY
}

# Buildx's docker-container driver ignores cgroup-parent with the systemd
# cgroup driver. Manage this container explicitly and connect through a private
# Unix socket; no BuildKit TCP listener or Docker socket enters the container.
# A manual limited archive can require separate daemon quota checks.
ensure_builder() {
guard
docker image inspect "$BUILDKIT_IMAGE" >/dev/null 2>&1 || { echo 'Preload the BuildKit image first' >&2; exit 1; }
if [[ -n "$RELEASE_ROOT" || -n "$BUILDKIT_BUNDLE" ]]; then
  [[ $(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$BUILDKIT_IMAGE") == linux/amd64 ]] || exit 1
  [[ ! -e "$BUILDKIT_SOCKET_DIR/buildkitd.sock" && ! -L "$BUILDKIT_SOCKET_DIR/buildkitd.sock" ]] || exit 1
fi
[[ ! -L "$BUILDKIT_SOCKET_DIR" ]] || { echo 'BuildKit socket directory must not be a symlink' >&2; exit 1; }
install -d -m 0700 "$BUILDKIT_SOCKET_DIR"
if docker volume inspect "$BUILDKIT_VOLUME" >/dev/null 2>&1; then
  [[ $(docker volume inspect --format '{{index .Labels "com.clarin.validation.builder"}}' "$BUILDKIT_VOLUME") == true ]] || { echo 'BuildKit volume name is already in use' >&2; exit 1; }
else
  docker volume create --label com.clarin.validation.builder=true "$BUILDKIT_VOLUME" >/dev/null
fi
# A stopped legacy QA builder can retain --cpus and GOMAXPROCS. Leave it
# intact and reuse only the labelled cache volume, never its runtime options.
if docker container inspect "$BUILDKIT_CONTAINER" >/dev/null 2>&1; then
  [[ -z "$RELEASE_ROOT" ]] || { echo 'Manual builder name is occupied' >&2; exit 1; }
  [[ $(docker inspect --format '{{index .Config.Labels "com.clarin.validation.builder"}}' "$BUILDKIT_CONTAINER") == true ]] || { echo 'BuildKit container name is already in use' >&2; exit 1; }
  [[ $(docker inspect --format '{{.HostConfig.CgroupParent}}' "$BUILDKIT_CONTAINER") == clarinbuild.slice ]] || { echo 'Existing BuildKit has an unexpected cgroup parent' >&2; exit 1; }
  [[ $(docker inspect --format '{{.HostConfig.CgroupnsMode}}' "$BUILDKIT_CONTAINER") == private ]] || { echo 'Existing BuildKit lacks a private cgroup namespace' >&2; exit 1; }
  [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") == false ]] || { echo 'Another builder is running' >&2; exit 1; }
  BUILDKIT_CONTAINER=clarin-validation-buildkit-task
fi
local users
users=$(docker ps --quiet --filter "volume=$BUILDKIT_VOLUME")
[[ -z "$users" ]] || { echo 'BuildKit cache volume is in use' >&2; exit 1; }
start_builder
builder_id=$(docker inspect --format '{{.Id}}' "$BUILDKIT_CONTAINER")
[[ "$builder_id" == "$BUILDER_OWNED" ]] || exit 1
verify_builder
}

start_builder() {
  local limits=(--memory 3g --memory-swap 3g) goenv=()
  local launcher=() daemon=() options=()
  if [[ -n "$RELEASE_ROOT" ]]; then
    limits=(--memory 4g --memory-swap 4g)
  fi
  if [[ "$LIMIT_CPU" == 1 ]]; then
    goenv=(--env GOMAXPROCS=1)
    if [[ -n "$RELEASE_ROOT" ]]; then
      limits+=(--cpus .6)
    else
      limits+=(--cpus .5)
    fi
  fi
  if [[ -n "$BUILDKIT_BUNDLE" ]]; then
    launcher=(--user 0:0 --workdir / --network bridge --no-healthcheck
      --entrypoint /opt/taskops/task-thp-exec --env BUILDKIT_SETUP_CGROUPV2_ROOT=1
      --env PATH=/opt/buildkit/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
      --mount "type=bind,source=$BUILDKIT_BUNDLE/bin,target=/opt/buildkit/bin,readonly"
      --mount "type=bind,source=$BUILDKIT_WRAPPER,target=/opt/taskops/task-thp-exec,readonly")
    daemon=(/opt/buildkit/bin/buildkitd)
    options=(--oci-worker-binary /opt/buildkit/bin/buildkit-runc --oci-worker-net host)
  fi
  guard
  BUILDER_OWNED=$(docker run --detach --pull=never --name "$BUILDKIT_CONTAINER" \
    --label com.clarin.validation.builder=true \
    --privileged --cgroupns private --cgroup-parent clarinbuild.slice \
    "${limits[@]}" "${launcher[@]}" --restart no \
    "${goenv[@]}" --env GODEBUG=disablethp=1 --env GOMEMLIMIT=1GiB \
    --mount "type=volume,source=$BUILDKIT_VOLUME,target=/var/lib/buildkit" \
    --mount "type=bind,source=$RECIPE_ROOT/buildkitd.toml,target=/etc/buildkit/buildkitd.toml,readonly" \
    --mount "type=bind,source=$BUILDKIT_SOCKET_DIR,target=/run/buildkit" \
    "$BUILDKIT_IMAGE" "${daemon[@]}" --addr unix:///run/buildkit/buildkitd.sock --config /etc/buildkit/buildkitd.toml "${options[@]}")
}

verify_builder() {
builder_parent=$(docker inspect --format '{{.HostConfig.CgroupParent}}' "$builder_id")
builder_pid=$(docker inspect --format '{{.State.Pid}}' "$builder_id")
[[ "$builder_parent" == clarinbuild.slice ]] || { echo 'BuildKit has an unexpected cgroup parent' >&2; exit 1; }
grep -q '/clarinbuild.slice/' "/proc/$builder_pid/cgroup" || { echo 'BuildKit is outside the bounded task cgroup' >&2; exit 1; }
[[ $(readlink "/proc/$builder_pid/ns/cgroup") != $(readlink /proc/1/ns/cgroup) ]] || { echo 'BuildKit shares the host cgroup namespace' >&2; exit 1; }
for _attempt in {1..60}; do
  guard
  if [[ -S "$BUILDKIT_SOCKET_DIR/buildkitd.sock" ]]; then break; fi
  sleep 1
done
[[ -S "$BUILDKIT_SOCKET_DIR/buildkitd.sock" ]] || { echo 'Private BuildKit socket is unavailable' >&2; exit 1; }
local group="/sys/fs/cgroup/clarinbuild.slice/docker-$builder_id.scope"
local controllers=(memory pids)
local memory=3221225472 percent=50
if [[ -n "$RELEASE_ROOT" ]]; then memory=4294967296; percent=60; fi
[[ $(< "$group/memory.max") == "$memory" && $(< "$group/memory.swap.max") == 0 ]] || exit 1
if [[ "$LIMIT_CPU" == 0 ]]; then
  [[ ! -e "$group/cpu.max" || $(< "$group/cpu.max") == 'max '* ]] || exit 1
else
  local quota period
  read -r quota period < "$group/cpu.max"
  [[ "$quota" =~ ^[0-9]+$ && "$period" =~ ^[0-9]+$ ]] && (( quota > 0 && 100*quota <= percent*period )) || exit 1
  controllers+=(cpu)
fi
if [[ -n "$RELEASE_ROOT" || -n "$BUILDKIT_BUNDLE" ]]; then
  [[ ! -L "$BUILDKIT_SOCKET_DIR/buildkitd.sock" ]] || exit 1
  [[ $(docker inspect --format '{{.Image}}' "$builder_id") == "$(docker image inspect --format '{{.Id}}' "$BUILDKIT_IMAGE")" ]] || exit 1
  if [[ -n "$BUILDKIT_BUNDLE" ]]; then
    grep -Fxq "0::/clarinbuild.slice/docker-$builder_id.scope/init" "/proc/$builder_pid/cgroup" || exit 1
    grep -Eq '^THP_enabled:[[:space:]]*0$' "/proc/$builder_pid/status" || exit 1
    [[ $(readlink "/proc/$builder_pid/exe") == /opt/buildkit/bin/buildkitd ]] || exit 1
    for controller in "${controllers[@]}"; do grep -qw "$controller" "$group/cgroup.subtree_control" || exit 1; done
  fi
  guard
fi
if docker buildx inspect "$BUILDER" >/dev/null 2>&1; then
  builder_info=$(docker buildx inspect "$BUILDER")
  grep -Eq '^Driver:[[:space:]]+remote$' <<< "$builder_info" || { echo 'Remove the previous task-owned docker-container builder before switching to the private remote driver' >&2; exit 1; }
  grep -Fq "unix://$BUILDKIT_SOCKET_DIR/buildkitd.sock" <<< "$builder_info" || { echo 'Existing remote builder uses a different endpoint' >&2; exit 1; }
else
  docker buildx create --name "$BUILDER" --driver remote "unix://$BUILDKIT_SOCKET_DIR/buildkitd.sock" >/dev/null
  BUILDX_CREATED=yes
fi
docker buildx inspect --bootstrap "$BUILDER"
}

stop_builder() {
  [[ -n "$BUILDER_OWNED" ]] || return 0
  [[ "$BUILDER_OWNED" =~ ^[a-f0-9]{64}$ && $(docker inspect --format '{{.Id}}' "$BUILDKIT_CONTAINER") == "$BUILDER_OWNED" ]] || return 1
  if docker container inspect "$BUILDKIT_CONTAINER" >/dev/null 2>&1; then
    [[ $(docker inspect --format '{{index .Config.Labels "com.clarin.validation.builder"}}' "$BUILDKIT_CONTAINER") == true ]] || { echo 'Refusing to stop an unrelated BuildKit container' >&2; return 1; }
    if [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") == true ]]; then
      docker stop --time 30 "$BUILDKIT_CONTAINER" >/dev/null
    fi
    [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") == false ]] || { echo 'BuildKit must stop before image import' >&2; return 1; }
    if [[ -n "$BUILDX_CREATED" ]]; then
      docker buildx rm "$BUILDER" >/dev/null || return 1
      BUILDX_CREATED=
    fi
    docker container rm "$BUILDER_OWNED" >/dev/null || return 1
    BUILDER_OWNED=
  fi
}

# Preserve a failed/partial archive for bounded retry or explicit final cleanup.
# Never thaw or restore task quotas here: the monitor owns those controls.
finish_build() {
  local status=$?
  trap - EXIT
  if ! stop_builder; then status=1; fi
  exit "$status"
}
trap finish_build EXIT

stage_context() {
  local context=$1
  local target="$WORK_DIR/$context"
  [[ "$target" == "$WORK_DIR/$ONLY" || -z "$RELEASE_ROOT" ]] && [[ ! -L "$target" ]] || exit 2
  mkdir -p "$target"
  rsync -a --delete --exclude=.env --exclude='.env.*' --exclude=node_modules --exclude=.next \
    --exclude=tsconfig.tsbuildinfo --exclude=sessions --exclude=.runtime --exclude=test-results \
    --exclude=playwright-report --exclude=coverage "$SOURCE_DIR/$context/" "$target/"
  # Build artifacts are prepared separately; the source mirror stays unchanged.
  if [[ "$context" == backend ]]; then
    cp "$SOURCE_DIR/CHANGELOG.md" "$target/CHANGELOG.md"
    cp "$SOURCE_DIR/docker-compose.yml" "$target/.upstream-compose.yml"
  fi
  printf '\n.env\n.env.*\n**/.env\n**/.env.*\n.git\nnode_modules\n.next\nsessions\n.runtime\n' >> "$target/.dockerignore"
}

export_image() {
  local service=$1 context=$2 dockerfile=$3 image=$4 artifact=$5
  shift 5
  ensure_builder
  stage_context "$context"
  guard
  echo "Building $service ($BUILD_VERSION)"
  # BuildKit exports first, the Docker daemon imports after it stops.
  docker buildx build --builder "$BUILDER" --progress=plain --provenance=false --sbom=false \
    --output "type=docker,dest=$artifact" --tag "$image" \
    --build-arg "BUILD_VERSION=$BUILD_VERSION" --label "io.clarin.build-version=$BUILD_VERSION" \
    "${BUILD_LABELS[@]}" --file "$dockerfile" "$@" "$WORK_DIR/$context" \
    2>&1 | tee "$LOG_DIR/build-$service.log"
  guard
  stop_builder
}

verify_import() {
  guard
  if [[ "$LIMIT_CPU" == 1 ]]; then
    python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" verify >/dev/null
    if [[ -n "$RELEASE_ROOT" ]]; then python3 "$DAEMON_LIMITS_SCRIPT" verify-parent >/dev/null; fi
  fi
}

load_archive() {
  if [[ "$LIMIT_CPU" == 0 ]]; then
    docker image load --input "$1"
  else
    python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" run --cwd "$SOURCE_DIR" -- \
      docker image load --input "$1"
  fi
}

qa_recipe() {
  case "$1" in
    backend|frontend) printf '%s/Dockerfile.%s\n' "$RECIPE_ROOT" "$1" ;;
    codex-bridge|offline-signer) printf '%s/deploy/Dockerfile.%s\n' "$SOURCE_DIR" "$1" ;;
    *) return 2 ;;
  esac
}

build_image() {
  local service=$1 context=$2 dockerfile
  shift 2
  guard
  if [[ "$LIMIT_CPU" == 1 ]]; then await_budget "$COMPILE_BUDGET" "$LAST_IMPORT_COMPLETED"; fi
  local image="$IMAGE_PREFIX/$service:$IMAGE_TAG"
  local artifact receipt="$ARTIFACT_DIR/$service.json" temp existing
  if [[ -n "$RELEASE_ROOT" ]]; then
    artifact="$ARTIFACT_DIR/$service.tar"
    [[ ! -e "$receipt" && ! -L "$receipt" && ! -L "$artifact" && ! -L "$artifact.metadata.json" ]] || exit 1
    if [[ -e "$artifact.metadata.json" ]]; then
      [[ -f "$artifact" && -f "$artifact.metadata.json" ]] || exit 1
      echo 'Verifying previous export for retry'
    else
      [[ ! -e "$artifact" ]] || { echo 'Inspect the incomplete export before retrying' >&2; exit 1; }
      existing=$(docker image ls --no-trunc --format '{{.ID}}' "$image")
      [[ -z "$existing" ]] || { echo 'Release tag already exists' >&2; exit 1; }
      temp=$(mktemp "$ARTIFACT_DIR/$service.XXXXXXXX.tar")
      export_image "$service" "$context" "$RECIPE_ROOT/Dockerfile.$service" "$image" "$temp" "$@" >/dev/null
      mv -n -- "$temp" "$artifact"
      [[ ! -e "$temp" ]] || exit 1
    fi
  else
    artifact=$(mktemp "$ARTIFACT_DIR/${service}-${IMAGE_TAG}.XXXXXXXX.tar")
    dockerfile=$(qa_recipe "$service")
    [[ -f "$dockerfile" && $(realpath -e -- "$dockerfile") == "$dockerfile" ]] || exit 2
    export_image "$service" "$context" "$dockerfile" "$image" "$artifact" "$@"
  fi
  guard
  [[ -f "$artifact" && ! -L "$artifact" && -s "$artifact" && $(stat -c %h "$artifact") == 1 ]] || { echo 'Docker image archive is unavailable' >&2; return 1; }
  chmod 0600 "$artifact"
  local metadata="$artifact.metadata.json" archive_sha
  archive_sha=$(python3 - "$artifact" "$image" "$metadata" "${REVISION:-}" "${SOURCE_HASH:-}" "$BUILD_VERSION" "${RECIPE_HASH:-}" "$BUILDKIT_IMAGE" <<'PY'
import hashlib,json,os,pathlib,re,sys,tarfile
path,image,metadata=pathlib.Path(sys.argv[1]),sys.argv[2],pathlib.Path(sys.argv[3])
revision,source,version,recipe,carrier=sys.argv[4:]
release=image.startswith("clarin-release/")
with tarfile.open(path,'r:*') as archive:
 def member_bytes(name,maximum=8388608):
  entry=archive.getmember(name)
  if not entry.isfile() or entry.size>maximum:raise SystemExit('Invalid Docker archive metadata')
  return archive.extractfile(entry).read()
 manifest=json.loads(member_bytes('manifest.json',1048576))
 def familiar(tag):return tag.removeprefix('docker.io/').removeprefix('index.docker.io/')
 if len(manifest)!=1 or image not in [familiar(tag) for tag in manifest[0].get('RepoTags',[])]:raise SystemExit('Docker archive tag mismatch')
 if release and len(manifest[0]['RepoTags'])!=1:raise SystemExit('Unexpected secondary tag')
 name=manifest[0]['Config']
 if pathlib.PurePosixPath(name).is_absolute() or '..' in pathlib.PurePosixPath(name).parts:raise SystemExit('Unsafe Docker archive config path')
 config_bytes=member_bytes(name)
 config=json.loads(config_bytes)
 if release:
  expected={'io.clarin.build-version':version,'org.opencontainers.image.revision':revision,
            'io.clarin.source-sha256':source,'io.clarin.build-recipe-sha256':recipe}
  labels=config['config']['Labels']
  if any(labels.get(key)!=val for key,val in expected.items()):raise SystemExit('Release labels changed')
  if config['architecture']!='amd64' or config['os']!='linux':raise SystemExit('Unexpected release platform')
  if image.startswith("clarin-release/backend:") and 'CLARIN_REVISION='+revision not in config['config']['Env']:
   raise SystemExit('Migration revision missing')
 config_digest='sha256:'+hashlib.sha256(config_bytes).hexdigest()
 diff_ids=config.get('rootfs',{}).get('diff_ids')
 if not isinstance(diff_ids,list) or not diff_ids or any(not re.fullmatch(r'sha256:[a-f0-9]{64}',value) for value in diff_ids):raise SystemExit('Docker archive has invalid root filesystem identifiers')
 bound=set()
 def bound_descriptor(descriptor,depth=0):
  digest=descriptor.get('digest','')
  if depth>4 or not re.fullmatch(r'sha256:[a-f0-9]{64}',digest):return False
  try:raw=member_bytes('blobs/sha256/'+digest.split(':')[1])
  except KeyError:return False
  if 'sha256:'+hashlib.sha256(raw).hexdigest()!=digest:raise SystemExit('OCI descriptor checksum mismatch')
  value=json.loads(raw)
  match=value.get('config',{}).get('digest')==config_digest
  children=value.get('manifests',[])
  if len(children)>32:raise SystemExit('Unexpected OCI descriptor count')
  for child in children:
   if bound_descriptor(child,depth+1):match=True
  if match:bound.add(digest)
  return match
 try:index_bytes=member_bytes('index.json',1048576)
 except KeyError:index_bytes=None
 if index_bytes is not None:
  index=json.loads(index_bytes)
  if len(index.get('manifests',[]))>32:raise SystemExit('Unexpected OCI index size')
  matches=[bound_descriptor(item) for item in index.get('manifests',[])]
  if any(matches):bound.add('sha256:'+hashlib.sha256(index_bytes).hexdigest())
checksum=hashlib.sha256()
with path.open('rb') as stream:
 for chunk in iter(lambda:stream.read(1048576),b''):checksum.update(chunk)
record=dict(config_digest=config_digest,manifest_digests=sorted(bound),diff_ids=diff_ids,
            architecture=config.get('architecture'),os=config.get('os'),variant=config.get('variant',''),
            archive_sha256=checksum.hexdigest(),image=image,commit=revision,source_sha256=source,
            build_version=version,recipe_sha256=recipe,buildkit_image=carrier)
if release and metadata.exists():
 if metadata.stat().st_nlink!=1 or json.loads(metadata.read_bytes())!=record:
  raise SystemExit('Previous archive or inputs have changed')
else:
 with os.fdopen(os.open(metadata,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as stream:
  json.dump(record,stream)
print(checksum.hexdigest())
PY
  )
  [[ "$archive_sha" =~ ^[a-f0-9]{64}$ ]] || { echo 'Docker archive verification failed' >&2; return 1; }
  if [[ "$LIMIT_CPU" == 1 ]]; then await_budget 5; fi
  verify_import
  existing=
  if [[ -n "$RELEASE_ROOT" ]]; then
    existing=$(docker image ls --no-trunc --format '{{.ID}}' "$image")
  fi
  if [[ -z "$existing" ]]; then
    echo "Importing $service with BuildKit stopped; archive_sha256=$archive_sha"
    load_archive "$artifact" 2>&1 | tee "$LOG_DIR/load-$service.log"
  fi
  verify_import
  local loaded_id
  loaded_id=$(python3 - "$metadata" "$image" <<'PY'
import hashlib,json,pathlib,re,shutil,subprocess,sys
expected=json.loads(pathlib.Path(sys.argv[1]).read_text())
image=json.loads(subprocess.check_output(['docker','image','inspect',sys.argv[2]],text=True))[0]
actual=image.get('Id','')
if not re.fullmatch(r'sha256:[a-f0-9]{64}',actual):raise SystemExit('Loaded image identifier is invalid')
if image.get('RootFS',{}).get('Layers')!=expected['diff_ids']:raise SystemExit('Loaded root filesystem differs from the archive')
if image.get('Architecture')!=expected['architecture'] or image.get('Os')!=expected['os'] or image.get('Variant','')!=expected['variant']:raise SystemExit('Loaded image platform differs from the archive')
bound=actual==expected['config_digest'] or actual in expected['manifest_digests']
# Docker 29's containerd image store identifies an image by its manifest,
# whereas the classic store uses the config digest. An importer may synthesize
# a new manifest, so verify its exact digest-to-config chain in the content
# store rather than accepting a matching tag or guessing its ID convention.
if not bound:
 if not shutil.which('ctr'):raise SystemExit('Containerd metadata tool is required to verify the loaded image')
 for address in ('/run/containerd/containerd.sock','/var/run/docker/containerd/containerd.sock'):
  socket=pathlib.Path(address)
  if not socket.is_socket():continue
  seen=set()
  def read_manifest(digest,depth=0):
   if depth>4 or digest in seen or not re.fullmatch(r'sha256:[a-f0-9]{64}',digest):return False
   seen.add(digest)
   result=subprocess.run(['ctr','--address',address,'--namespace','moby','content','get',digest],capture_output=True,timeout=30)
   if result.returncode or len(result.stdout)>8388608:return False
   if 'sha256:'+hashlib.sha256(result.stdout).hexdigest()!=digest:return False
   value=json.loads(result.stdout)
   if value.get('config',{}).get('digest')==expected['config_digest']:return True
   children=value.get('manifests',[])
   if len(children)>32:return False
   return any(read_manifest(child.get('digest',''),depth+1) for child in children)
  if read_manifest(actual):bound=True;break
if not bound:raise SystemExit('Loaded image manifest does not bind the exported config')
print(actual)
PY
  )
  [[ "$loaded_id" =~ ^sha256:[a-f0-9]{64}$ ]] || { echo 'Loaded image identity verification failed' >&2; return 1; }
  [[ "$artifact" == "$ARTIFACT_DIR/"* && -f "$artifact" && ! -L "$artifact" ]] || return 1
  [[ "$metadata" == "$artifact.metadata.json" && -f "$metadata" && ! -L "$metadata" ]] || return 1
  if [[ -n "$RELEASE_ROOT" ]]; then
    python3 - "$metadata" "$receipt" "$loaded_id" "$service" <<'PY'
import json,sys
with open(sys.argv[1]) as stream:
 record=json.load(stream)
record.update(image_id=sys.argv[3],service=sys.argv[4],status='loaded_and_verified')
with open(sys.argv[2],'x') as stream:
 json.dump(record,stream,sort_keys=True)
PY
  fi
  rm -- "$artifact" "$metadata"
  if [[ "$LIMIT_CPU" == 1 ]]; then LAST_IMPORT_COMPLETED=$(python3 -c 'import time; print(time.monotonic())'); fi
  echo "Image verified: $image $loaded_id; temporary archive removed."
}

# Eros and offline are disabled for this empty instance. Auxiliary images are
# opt-in so the normal deployment retains only the two application images.
if [[ "$ONLY" == offline-signer ]]; then build_image offline-signer offline-signer; fi
if [[ "$ONLY" == codex-bridge ]]; then build_image codex-bridge codex-bridge; fi
if [[ "$ONLY" == all || "$ONLY" == backend ]]; then build_image backend backend; fi
if [[ "$ONLY" == all || "$ONLY" == frontend ]]; then
  build_image frontend frontend \
    --build-arg "NEXT_PUBLIC_API_URL=$APP_ORIGIN" \
    --build-arg "NEXT_PUBLIC_WS_URL=wss://${APP_ORIGIN#https://}" \
    --build-arg "NEXT_PUBLIC_APP_URL=$APP_ORIGIN" \
    --build-arg "NEXT_PUBLIC_MARKETING_URL=$APP_ORIGIN"
fi
