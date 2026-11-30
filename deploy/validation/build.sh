#!/usr/bin/env bash
set -euo pipefail
umask 077

SOURCE_DIR=/root/deploy/clarin/source
WORK_DIR=/root/deploy/clarin/build-contexts
LOG_DIR=/root/deploy/clarin/logs
ARTIFACT_DIR=/root/deploy/clarin/build-artifacts
GUARD_SCRIPT=${CLARIN_GUARD_SCRIPT:-/root/deploy/clarin/ops/cpu_guard.py}
DAEMON_LIMITS_SCRIPT=${CLARIN_DAEMON_LIMITS_SCRIPT:-/root/deploy/clarin/ops/daemon_limits.py}
: "${CLARIN_GUARD_STATE_DIR:?Set CLARIN_GUARD_STATE_DIR to the active CPU monitor state directory}"
IMAGE_TAG=${CLARIN_IMAGE_TAG:-4d280332}
COMPILE_BUDGET=${CLARIN_COMPILE_BUDGET:-20}
BUILDER=${CLARIN_BUILDER:-clarin-validation}
BUILDKIT_CONTAINER=clarin-validation-buildkit
BUILDKIT_VOLUME=clarin_validation_buildkit_state
BUILDKIT_SOCKET_DIR=/root/deploy/clarin/buildkit-socket
BUILDKIT_IMAGE=${CLARIN_BUILDKIT_IMAGE:-moby/buildkit:buildx-stable-1}
APP_ORIGIN=https://clarin.naperu.cloud
ONLY=all
if [[ ${1:-} == --only && $# == 2 ]]; then ONLY=$2; elif [[ $# != 0 ]]; then echo 'Usage: build.sh [--only backend|frontend|codex-bridge|offline-signer]' >&2; exit 2; fi
case "$ONLY" in all|backend|frontend|codex-bridge|offline-signer) ;; *) echo 'Unsupported image' >&2; exit 2 ;; esac
[[ "$IMAGE_TAG" =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$ ]] || exit 2
[[ "$BUILDER" =~ ^clarin-validation[-a-zA-Z0-9]*$ ]] || exit 2
[[ "$COMPILE_BUDGET" =~ ^([5-9]|1[0-9]|20)$ ]] || exit 2
mkdir -p "$WORK_DIR" "$LOG_DIR"
[[ ! -L "$ARTIFACT_DIR" ]] || { echo 'Build artifact directory must not be a symlink' >&2; exit 1; }
install -d -m 0700 "$ARTIFACT_DIR"
exec 9>/root/deploy/clarin/build.lock
flock -n 9 || { echo 'Another Clarin build is running' >&2; exit 75; }

guard() { python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" status >/dev/null; }
guard
cd "$SOURCE_DIR"
BUILD_VERSION=$(python3 -c 'import json; print(json.load(open("deployment-manifest.json"))["build_version"])')
export GOMAXPROCS=1 GOFLAGS=-p=1
LAST_IMPORT_COMPLETED=0

# A budget reduction is acknowledged immediately. Every increase is accepted
# only by the live monitor after its complete valid low-CPU window. After an
# import, require a fresh minute before restarting a memory-intensive builder.
await_budget() {
  python3 - "$GUARD_SCRIPT" "$CLARIN_GUARD_STATE_DIR" "$1" "${2:-0}" <<'PY'
import json,pathlib,subprocess,sys,time
script,directory,target,since=sys.argv[1],pathlib.Path(sys.argv[2]),int(sys.argv[3]),float(sys.argv[4])
deadline=time.monotonic()+3600
announced=False
while time.monotonic()<deadline:
 state=json.loads((directory/'state.json').read_text())
 now=time.monotonic()
 if not 0<=now-state['monotonic']<=1.5:
  raise SystemExit('CPU measurement is stale; refusing new build/import work')
 if state['mode'] not in ('running','paused'):
  raise SystemExit('CPU guard has stopped this work')
 current=state['budget_one_core_percent']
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
# Authorized shared-daemon parent quotas are also required for image import.
ensure_builder() {
docker image inspect "$BUILDKIT_IMAGE" >/dev/null 2>&1 || { echo 'Preload the BuildKit image under the monitored daemon quotas first' >&2; exit 1; }
[[ ! -L "$BUILDKIT_SOCKET_DIR" ]] || { echo 'BuildKit socket directory must not be a symlink' >&2; exit 1; }
install -d -m 0700 "$BUILDKIT_SOCKET_DIR"
if docker volume inspect "$BUILDKIT_VOLUME" >/dev/null 2>&1; then
  [[ $(docker volume inspect --format '{{index .Labels "com.clarin.validation.builder"}}' "$BUILDKIT_VOLUME") == true ]] || { echo 'BuildKit volume name is already in use' >&2; exit 1; }
else
  docker volume create --label com.clarin.validation.builder=true "$BUILDKIT_VOLUME" >/dev/null
fi
if docker container inspect "$BUILDKIT_CONTAINER" >/dev/null 2>&1; then
  [[ $(docker inspect --format '{{index .Config.Labels "com.clarin.validation.builder"}}' "$BUILDKIT_CONTAINER") == true ]] || { echo 'BuildKit container name is already in use' >&2; exit 1; }
  [[ $(docker inspect --format '{{.HostConfig.CgroupParent}}' "$BUILDKIT_CONTAINER") == clarinbuild.slice ]] || { echo 'Existing BuildKit has an unexpected cgroup parent' >&2; exit 1; }
  [[ $(docker inspect --format '{{.HostConfig.CgroupnsMode}}' "$BUILDKIT_CONTAINER") == private ]] || { echo 'Existing BuildKit lacks a private cgroup namespace' >&2; exit 1; }
  builder_environment=$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$BUILDKIT_CONTAINER")
  grep -Fxq 'GODEBUG=disablethp=1' <<< "$builder_environment" && grep -Fxq 'GOMEMLIMIT=1GiB' <<< "$builder_environment" || { echo 'Recreate only the task-owned BuildKit container to apply its Go memory settings; preserve its cache volume' >&2; exit 1; }
  if [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") != true ]]; then docker start "$BUILDKIT_CONTAINER" >/dev/null; fi
else
  docker run --detach --pull=never --name "$BUILDKIT_CONTAINER" \
    --label com.clarin.validation.builder=true \
    --privileged --cgroupns private --cgroup-parent clarinbuild.slice \
    --cpus .5 --memory 3g --memory-swap 3g --restart no \
    --env GOMAXPROCS=1 --env GODEBUG=disablethp=1 --env GOMEMLIMIT=1GiB \
    --mount "type=volume,source=$BUILDKIT_VOLUME,target=/var/lib/buildkit" \
    --mount "type=bind,source=$SOURCE_DIR/deploy/validation/buildkitd.toml,target=/etc/buildkit/buildkitd.toml,readonly" \
    --mount "type=bind,source=$BUILDKIT_SOCKET_DIR,target=/run/buildkit" \
    "$BUILDKIT_IMAGE" --addr unix:///run/buildkit/buildkitd.sock --config /etc/buildkit/buildkitd.toml >/dev/null
fi
builder_id=$(docker inspect --format '{{.Id}}' "$BUILDKIT_CONTAINER")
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
if docker buildx inspect "$BUILDER" >/dev/null 2>&1; then
  builder_info=$(docker buildx inspect "$BUILDER")
  grep -Eq '^Driver:[[:space:]]+remote$' <<< "$builder_info" || { echo 'Remove the previous task-owned docker-container builder before switching to the private remote driver' >&2; exit 1; }
  grep -Fq "unix://$BUILDKIT_SOCKET_DIR/buildkitd.sock" <<< "$builder_info" || { echo 'Existing remote builder uses a different endpoint' >&2; exit 1; }
else
  docker buildx create --name "$BUILDER" --driver remote "unix://$BUILDKIT_SOCKET_DIR/buildkitd.sock" >/dev/null
fi
docker buildx inspect --bootstrap "$BUILDER"
}

stop_builder() {
  if docker container inspect "$BUILDKIT_CONTAINER" >/dev/null 2>&1; then
    [[ $(docker inspect --format '{{index .Config.Labels "com.clarin.validation.builder"}}' "$BUILDKIT_CONTAINER") == true ]] || { echo 'Refusing to stop an unrelated BuildKit container' >&2; return 1; }
    if [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") == true ]]; then
      docker stop --time 30 "$BUILDKIT_CONTAINER" >/dev/null
    fi
    [[ $(docker inspect --format '{{.State.Running}}' "$BUILDKIT_CONTAINER") == false ]] || { echo 'BuildKit must stop before image import' >&2; return 1; }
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
  [[ "$target" == /root/deploy/clarin/build-contexts/* && ! -L "$target" ]] || exit 2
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

build_image() {
  local service=$1 context=$2 dockerfile=$3
  shift 3
  guard
  await_budget "$COMPILE_BUDGET" "$LAST_IMPORT_COMPLETED"
  ensure_builder
  stage_context "$context"
  local image="clarin-validation/$service:$IMAGE_TAG"
  local artifact
  artifact=$(mktemp "$ARTIFACT_DIR/${service}-${IMAGE_TAG}.XXXXXXXX.tar")
  echo "Building $service ($BUILD_VERSION)"
  # Export and import must not overlap. The file exporter keeps the shared
  # Docker daemon out of compilation and its BuildKit-resident memory peak.
  docker buildx build --builder "$BUILDER" --progress=plain --provenance=false --sbom=false \
    --output "type=docker,dest=$artifact" --tag "$image" \
    --build-arg "BUILD_VERSION=$BUILD_VERSION" --label "io.clarin.build-version=$BUILD_VERSION" \
    --file "$SOURCE_DIR/$dockerfile" "$@" "$WORK_DIR/$context" \
    2>&1 | tee "$LOG_DIR/build-$service.log"
  guard
  [[ -f "$artifact" && ! -L "$artifact" && -s "$artifact" ]] || { echo 'Docker image archive is unavailable' >&2; return 1; }
  chmod 0600 "$artifact"
  await_budget 5
  stop_builder
  guard
  python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" verify >/dev/null
  python3 "$DAEMON_LIMITS_SCRIPT" verify-parent >/dev/null
  local metadata="$artifact.metadata.json" archive_sha
  archive_sha=$(python3 - "$artifact" "$image" "$metadata" <<'PY'
import hashlib,json,os,pathlib,re,sys,tarfile
path,image,metadata=pathlib.Path(sys.argv[1]),sys.argv[2],pathlib.Path(sys.argv[3])
with tarfile.open(path,'r:*') as archive:
 def member_bytes(name,maximum=8388608):
  entry=archive.getmember(name)
  if not entry.isfile() or entry.size>maximum:raise SystemExit('Invalid Docker archive metadata')
  return archive.extractfile(entry).read()
 manifest=json.loads(member_bytes('manifest.json',1048576))
 def familiar(tag):return tag.removeprefix('docker.io/').removeprefix('index.docker.io/')
 if len(manifest)!=1 or image not in [familiar(tag) for tag in manifest[0].get('RepoTags',[])]:raise SystemExit('Docker archive tag mismatch')
 name=manifest[0]['Config']
 if pathlib.PurePosixPath(name).is_absolute() or '..' in pathlib.PurePosixPath(name).parts:raise SystemExit('Unsafe Docker archive config path')
 config_bytes=member_bytes(name)
 config=json.loads(config_bytes)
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
with os.fdopen(os.open(metadata,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as stream:
 json.dump({'config_digest':config_digest,'manifest_digests':sorted(bound),'diff_ids':diff_ids,
            'architecture':config.get('architecture'),'os':config.get('os'),'variant':config.get('variant',''),
            'archive_sha256':checksum.hexdigest()},stream)
print(checksum.hexdigest())
PY
  )
  [[ "$archive_sha" =~ ^[a-f0-9]{64}$ ]] || { echo 'Docker archive verification failed' >&2; return 1; }
  echo "Importing $service with BuildKit stopped; archive_sha256=$archive_sha"
  # The CLI runs in its own task unit. The shared daemon/containerd work must
  # additionally remain under the separately installed non-delegated caps.
  python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" run --cwd "$SOURCE_DIR" -- \
    docker image load --input "$artifact" \
    2>&1 | tee "$LOG_DIR/load-$service.log"
  guard
  python3 "$GUARD_SCRIPT" --state-dir "$CLARIN_GUARD_STATE_DIR" verify >/dev/null
  python3 "$DAEMON_LIMITS_SCRIPT" verify-parent >/dev/null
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
  rm -- "$artifact" "$metadata"
  LAST_IMPORT_COMPLETED=$(python3 -c 'import time; print(time.monotonic())')
  echo "Image verified: $image $loaded_id; temporary archive removed."
}

# Eros and offline are disabled for this empty instance. Auxiliary images are
# opt-in so the normal deployment retains only the two application images.
if [[ "$ONLY" == offline-signer ]]; then build_image offline-signer offline-signer deploy/Dockerfile.offline-signer; fi
if [[ "$ONLY" == codex-bridge ]]; then build_image codex-bridge codex-bridge deploy/Dockerfile.codex-bridge; fi
if [[ "$ONLY" == all || "$ONLY" == backend ]]; then build_image backend backend deploy/validation/Dockerfile.backend; fi
if [[ "$ONLY" == all || "$ONLY" == frontend ]]; then
  build_image frontend frontend deploy/validation/Dockerfile.frontend \
    --build-arg "NEXT_PUBLIC_API_URL=$APP_ORIGIN" \
    --build-arg "NEXT_PUBLIC_WS_URL=wss://${APP_ORIGIN#https://}" \
    --build-arg "NEXT_PUBLIC_APP_URL=$APP_ORIGIN" \
    --build-arg "NEXT_PUBLIC_MARKETING_URL=$APP_ORIGIN"
fi
