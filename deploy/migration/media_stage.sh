#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ "$(hostname -s)" == srv2210725 ]]
volume=clarin_migration_minio_data
network=clarin-migration-media
container=clarin-migration-minio
owner=io.clarin.migration.media
cpus=${1:-0.15}
case "$cpus" in 0.15|0.30|0.40) ;; *) exit 1 ;; esac
image=$(docker inspect --format '{{.Image}}' clarin-validation-minio)
if docker volume inspect "$volume" >/dev/null 2>&1; then
  [[ "$(docker volume inspect --format '{{index .Labels "io.clarin.migration.media"}}' "$volume")" == 20261130 ]]
else
  docker volume create --label "$owner=20261130" "$volume" >/dev/null
fi
if ! docker network inspect "$network" >/dev/null 2>&1; then
  docker network create --driver bridge --internal --label "$owner=20261130" "$network" >/dev/null
fi
[[ "$(docker network inspect --format '{{.Internal}} {{index .Labels "io.clarin.migration.media"}}' "$network")" == 'true 20261130' ]]
if docker container inspect "$container" >/dev/null 2>&1; then
  [[ "$(docker inspect -f '{{index .Config.Labels "io.clarin.migration.media"}} {{.Image}} {{.HostConfig.CgroupParent}}' "$container")" == "20261130 $image clarinbuild.slice" ]]
  [[ "$(docker inspect -f '{{range .Mounts}}{{.Name}} {{.Destination}}{{end}}' "$container")" == "$volume /data" ]]
  [[ "$(docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}' "$container")" == "$network" ]]
fi
# The staging server has exclusive ownership until the production handoff.
while read -r user; do [[ -z "$user" || "$user" == "$container" ]]; done < <(docker ps -a --filter "volume=$volume" --format '{{.Names}}')
if ! docker container inspect "$container" >/dev/null 2>&1; then
  docker run -d --name "$container" --restart no --pull never --network "$network" \
    --label "$owner=20261130" --label traefik.enable=false --cgroup-parent clarinbuild.slice \
    --cpus "$cpus" --memory 768m --memory-swap 768m --env-file /etc/clarin/validation/minio.env \
    --mount "type=volume,source=$volume,target=/data" "$image" server /data --console-address :9001 >/dev/null
else
  desired=$(awk -v n="$cpus" 'BEGIN {printf "%.0f", n * 1000000000}')
  if [[ "$(docker inspect -f '{{.HostConfig.NanoCpus}}' "$container")" != "$desired" ]]; then
    docker update --cpus "$cpus" "$container" >/dev/null
  fi
  if [[ "$(docker inspect -f '{{.State.Running}}' "$container")" != true ]]; then
    docker start "$container" >/dev/null
  fi
fi
for attempt in {1..30}; do
  if docker exec "$container" mc ready local >/dev/null 2>&1; then
    echo "Private staging MinIO is ready"
    exit 0
  fi
  sleep 1
done
echo "Staging MinIO readiness timeout" >&2
exit 1
