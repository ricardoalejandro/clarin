# Recursos, entregas y repositorio

## Resources for all Clarín tasks

- CPU restrictions are off by default for every task, including independent QA, builds, migrations, maintenance, preparation, deployment and rollback. On the VPS, observe host CPU passively in consecutive one-second monotonic windows. Report peaks, averages and gaps. Do not apply CPU quotas, pauses, freezes, abort thresholds or recovery waits by default.
- Only when the user explicitly requests CPU controls for a specific task, apply the requested limits to that task alone. Record the prior state, verify the effective settings, and restore them on completion, failure or cancellation. Confirm the temporary controls are gone. Never carry the request over to another task.
- Preserve shared host, service and container limits. Keep the dedicated task's `MemoryHigh=4G`, BuildKit's 4 GiB limit and existing container memory limits. Keep `GODEBUG=disablethp=1` confined to the Go builder. See [VPS measurement and cleanup](../../deploy/portainer/OPERATIONS.md#5-medición-del-vps-y-cierre).

## Mandatory Deployment Rule

- Add an entry to `backend/internal/api/novedades.txt` only when users can notice a meaningful change and understand how it affects them. Describe what they can do, see or expect in the product in plain Spanish. For a mixed PR, mention only the useful user-facing changes. Skip internal work, maintenance and minor changes with no clear user benefit. Leave the latest entry and its version untouched in that case. Document technical details in the PR and keep the required deployment manifest separate from product news.
- Follow [manual releases](../../deploy/portainer/OPERATIONS.md) for every PR and every handoff. Use the [PR template](../../.github/pull_request_template.md) and add a new declarative change file under `deploy/portainer/changes/` for every runtime change. Validate the exact commit with `python -B deploy/portainer/clarin_release.py validar --base <pr-base-sha> --ref <target-sha>`. Do not edit an already published change file.
- Before declaring a PR ready for production, confirm the deployed Git SHA from the current release manifest or verified receipt. Repeat validation with `--base <deployed-sha> --ref <target-sha>` and review all unreleased changes. Identical files can have divergent histories. If the deployed SHA is unavailable or validation reports `divergent_history`, report the gap and keep the release pending. Never substitute `main` for an unverified production base.
- Production is manual, via the trusted SSH client and Portainer. A merge, push, successful test or mention of main is never permission to publish. An explicit request to deploy PR N authorizes that specific release. Reuse verified artifacts for the same inputs. Record private receipts outside Git. If verification fails or the outcome is uncertain, reconcile read-only, report and wait for a separate explicit rollback decision. Never issue an automatic second PUT, Down migration or database restore.

- When the user explicitly requests a deployment, follow it through to runtime verification unless a safety check or missing authorization blocks it.
- On `vps_kvm2`, connect with `ssh vps_kvm2` and follow the [current production procedure](../../deploy/portainer/OPERATIONS.md). The source mirror is `/root/deploy/clarin/source`. Resolve the live containers from the `com.docker.compose.project=clarin` and service labels before running checks.
- Materialize QA sources in a private physical tree and verify their manifest and hashes before patching. Each editable source must have one physical link, with real directories along its path. Preserve historical recovery sources and verify their inventory separately.
- A deployment is not complete until runtime verification has actually run:
  - `docker ps --filter name=clarin`
  - `docker exec clarin-validation-backend wget -qO- http://127.0.0.1:8080/health` for the current backend container
  - backend/frontend logs with `docker logs --tail=...`
  - `/api/version` when version/startup wiring is relevant
- For database or MCP schema changes, verify the live PostgreSQL service after deploy. Its current container is `clarin-validation-postgres`. Use the service's configured database and user for focused SQL checks without printing credentials.
- For MCP changes, also verify `/mcp` without a bearer token returns `401 Unauthorized`.
- Put new SQL changes in immutable embedded Goose migrations under `backend/pkg/database/migrations/`. Keep installation and startup on the same registry. Add a postcondition, synthetic PostgreSQL upgrade test, compatibility assessment and recovery plan. Never put required changes only in seeds, bootstrap helpers or one-off commands.
- Never tell the user something is deployed, migrated, healthy, or protected unless those exact runtime checks were performed in this session.

## Git And Safety

- Fetch `origin/main` before starting each new PR and branch from that revision. When the deployed SHA is known, check `git merge-base --is-ancestor <deployed-sha> origin/main`. Flag any deployed work still missing from the branch history.
- Follow the review workflow for future changes: work on a focused `codex/` branch, implement the requested scope, run the applicable checks, and create a pull request with the concrete behavior, validation results, and remaining limitations. Attach the PR to the Codex chat. A draft PR is appropriate while verification is still in progress; never mark unrun checks as passed.
- Keep implementation, PR review, merge, and deployment as separate steps. Do not commit directly to `main`, merge the PR, or deploy unless the user explicitly requests that step. If deployment is subsequently requested, follow the Mandatory Deployment Rule and its runtime checks.
- For an authorized merge into `main`, use **Create a merge commit** (`merge`) and pin the reviewed PR head SHA. If the head changes, review it again. Do not use squash or rebase merges because they can drop the published commit from the ancestry of `main`.
- After merging, fetch `origin/main` again and verify `git merge-base --is-ancestor <pr-head-sha> origin/main`. For an already deployed PR, repeat the ancestry check with the deployed SHA and review any differences with `git diff <deployed-sha> origin/main`.
- Do not revert unrelated work in the tree. Treat existing dirty files as active user work unless the user explicitly asks to discard them.
- Do not print or commit secrets, `.env` contents, JWTs, cookies, API keys, MinIO credentials, WhatsApp session material, or raw imported personal data.
- Keep changes focused and explain any remaining risk or unverified area clearly.
