#!/usr/bin/env python3
"""PostgreSQL 16 rehearsal for Clarín. No application connects to the clone."""
import argparse
import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import select
import shutil
import signal
import socket
import subprocess as sp
import sys
import time

from postgres_checks import normalize_inventory, object_references
import postgres_continuity as continuity

ORIGIN = 'srv1095953'
DESTINATION = 'srv2210725'
STATE = Path('/run/clarin-validation-migrate-01')
HOST = socket.gethostname().partition('.')[0]
BASES = {ORIGIN: Path('/root/clarin-migrate-20261130'),
         DESTINATION: Path('/root/deploy/clarin/migrate-20261130')}
SOURCE_PG = 'clarin-postgres'
NEW_PG = 'clarin-validation-postgres'
CLUSTER_IMAGE = 'sha256:4327b9fd295502f326f44153a1045a7170ddbfffed1c3829798328556cfd09e2'
FILES = ('source.json', 'inventory.json', 'clarin.dump')
ZSTD_FILES = ('source.json', 'inventory.json', 'transport.json', 'clarin.dump.zst')
PG_ROLE = 'clarin'
DB = 'clarin'


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def docker(*args):
    return sp.check_output(['docker', *args], text=True, stderr=sp.DEVNULL).strip()


def private_dir(path):
    require(path.resolve() == path, 'Unexpected private path')
    path.mkdir(mode=0o700, parents=True, exist_ok=True)
    require(path.is_dir() and path.stat().st_uid == 0 and path.stat().st_mode & 0o077 == 0,
            'Private directory permissions are required')
    return path


def save(path, data):
    with path.open('x') as stream:
        json.dump(data, stream, sort_keys=True)
        stream.write('\n')


def digest(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def guard_ready():
    try:
        s = json.loads((STATE / 'state.json').read_text())
        return s['mode'] == 'running' and 0 <= time.monotonic() - s['monotonic'] <= 1.0
    except (KeyError, OSError, ValueError):
        return False


def in_task():
    return '/clarinbuild.slice/' in Path('/proc/self/cgroup').read_text()


def require_task():
    require(guard_ready() and in_task(), 'Fresh running CPU guard and task slice required')


def guarded(command):
    return [sys.executable, str(BASES[HOST] / 'cpu_guard.py'), '--state-dir', str(STATE),
            'run', '--', *command]


def namespace(container):
    # Enter only mount and network namespaces. Client remains in the guard's cgroup.
    pid = docker('inspect', '-f', '{{.State.Pid}}', container)
    require(pid.isdigit() and int(pid) > 1, 'Required container is unavailable')
    require(docker('inspect', '-f', '{{.Image}}', container) == CLUSTER_IMAGE, 'Unexpected PostgreSQL image')
    return ['nsenter', '-t', pid, '--mount', '--net', '--root', '--wd=/', '--']


class PG:
    def __init__(self, container, appname, db=DB):
        self.namespace = namespace(container)
        self.database = db
        self.env = {**os.environ, 'PGAPPNAME': appname, 'PGCONNECT_TIMEOUT': '5',
                    'PGOPTIONS': '-c max_parallel_workers_per_gather=0 -c max_parallel_maintenance_workers=0'}

    def cmd(self, name, *args):
        return self.namespace + ['/usr/local/bin/' + name, *args]

    def psql(self):
        return self.cmd('psql', '-XqAt', '-w', '-v', 'ON_ERROR_STOP=1', '-U', PG_ROLE, '-d', self.database)

    def query(self, sql, timeout=60):
        return sp.run(self.psql(), input=sql, capture_output=True, text=True,
                      env=self.env, check=True, timeout=timeout).stdout.strip()


@contextlib.contextmanager
def snapshot(pg, errors):
    p = sp.Popen(pg.psql(), stdin=sp.PIPE, stdout=sp.PIPE, stderr=errors, env=pg.env, text=True)
    try:
        p.stdin.write('BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\nSELECT pg_export_snapshot();\n')
        p.stdin.flush()
        require(select.select([p.stdout], [], [], 30)[0], 'Snapshot export timed out')
        value = p.stdout.readline().strip()
        require(re.fullmatch(r'[A-Fa-f0-9]+-[A-Fa-f0-9]+-[A-Fa-f0-9]+', value), 'Invalid snapshot')
        yield value
    finally:
        p.stdin.close()
        try:
            p.wait(timeout=10)
        except sp.TimeoutExpired:
            p.terminate()
            p.wait(timeout=5)
        p.stdout.close()


def inventory(pg, snap=None, with_continuity=False):
    start = 'BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n'
    if snap:
        start += "SET TRANSACTION SNAPSHOT '" + snap + "';\n"
    sql = Path(__file__).with_name('postgres_inventory.sql').read_text()
    if with_continuity:
        sql += '\n' + continuity.sql()
    lines = pg.query(start + sql + '\nCOMMIT;\n', timeout=3600).splitlines()
    rows = [json.loads(x) for x in lines]
    require(any(x[0] == 'rows' for x in rows), 'Inventory lacks table counts')
    return sorted(rows, key=lambda x: json.dumps(x, ensure_ascii=True))


def sequence_positions(pg):
    lines=pg.query(r"""BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT format('SELECT json_build_array(%L,last_value,is_called) FROM %I.%I',
              schemaname||'.'||sequencename,schemaname,sequencename) FROM pg_sequences
\gexec
COMMIT;
""").splitlines()
    return sorted(json.loads(x) for x in lines)


def database_quota(container):
    pid = docker('inspect', '-f', '{{.State.Pid}}', container)
    rel = Path('/proc', pid, 'cgroup').read_text().strip().split('::')[-1].lstrip('/')
    q, period = (Path('/sys/fs/cgroup') / rel / 'cpu.max').read_text().split()
    require(q != 'max' and int(q) / int(period) <= .4, 'Database server lacks its temporary CPU cap')


def source_writers_stopped(pg):
    running = docker('ps', '--filter', 'label=com.docker.compose.project=clarin', '--format', '{{.Names}}').splitlines()
    allowed = {'clarin-postgres','clarin-minio','clarin-redis'}
    require('clarin-postgres' in running and not set(running)-allowed,
            'Production application or workers still active; final snapshot refused')
    require(pg.query("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() "
                     "AND backend_type='client backend' AND pid<>pg_backend_pid()") == '0',
            'Unaccounted production connections remain; final snapshot refused')


def dump(directory, tag, final=False):
    require_task()
    database_quota(SOURCE_PG)
    pg = PG(SOURCE_PG, 'clarin_rehearsal_' + tag)
    require(not any((directory / f).exists() for f in FILES), 'Use a new run for every snapshot')
    started = time.monotonic()
    if final:
        source_writers_stopped(pg)
    with (directory / 'dump.stderr').open('xb') as errors, snapshot(pg, errors) as snap:
        rows = inventory(pg, snap, with_continuity=final)
        raw = docker('inspect', '-f', '{{json .Config.Env}}', 'clarin-backend')
        config = dict(entry.split('=',1) for entry in json.loads(raw) if '=' in entry)
        user = config['ADMIN_USER']
        if final:
            continuity.vault_coverage(pg,config)
        require(user, 'Missing production bootstrap identity')
        # Only a fingerprint travels in the private manifest. Neither username nor
        # account identifiers enter a process argument, public report or log.
        admin_fingerprint = hashlib.sha256(user.encode()).hexdigest()
        require(bootstrap_matches(pg, admin_fingerprint), 'Original bootstrap user does not already exist')
        begin_dump = time.monotonic()
        with (directory / 'clarin.dump.partial').open('xb') as output:
            sp.run(pg.cmd('pg_dump', '-U', PG_ROLE, '-d', DB, '-w', '-Fc', '-Z', '0',
                          '--lock-wait-timeout=15s', '--snapshot=' + snap),
                   stdout=output, stderr=errors, stdin=sp.DEVNULL, env=pg.env, check=True)
        dumped = time.monotonic()
    partial = directory / 'clarin.dump.partial'
    if final:
        source_writers_stopped(pg)
    # A pg_restore listing checks that the archive TOC is readable. Full restore verifies payload.
    with partial.open('rb') as stream, (directory / 'toc.txt').open('xb') as toc:
        sp.run(pg.cmd('pg_restore', '--list'), stdin=stream, stdout=toc, stderr=sp.DEVNULL, check=True)
    partial.rename(directory / 'clarin.dump')
    save(directory / 'inventory.json', rows)
    archive = directory / 'clarin.dump'
    report = {'archive_sha256': digest(archive), 'archive_bytes': archive.stat().st_size,
              'inventory_sha256': digest(directory / 'inventory.json'), 'dump_seconds': dumped - begin_dump,
              'bootstrap_sha256':admin_fingerprint,
              'final_frozen_source':final,
              'snapshot_and_checks_seconds': time.monotonic() - started, 'tables': sum(r[0]=='rows' for r in rows)}
    if final:
        report['frozen_sequence_positions'] = sequence_positions(pg)
    save(directory / 'source.json', report)
    print(json.dumps({k:report[k] for k in ('archive_bytes','dump_seconds','snapshot_and_checks_seconds','tables')}))


def bootstrap_matches(pg, value):
    require(re.fullmatch(r'[a-f0-9]{64}',value), 'Invalid bootstrap fingerprint')
    return pg.query("SELECT count(*)=1 FROM public.users WHERE encode(sha256(convert_to(username,'UTF8')),'hex')='" +
                    value + "';") == 't'


def supervise(directory, tag, final=False, live=False):
    require(not in_task() and guard_ready(), 'Supervisor must run outside the guarded task slice')
    container = NEW_PG if live else SOURCE_PG
    database_quota(container)
    name = ('clarin_cutcheck_' if live else 'clarin_rehearsal_') + tag
    ctl = PG(container, 'clarin_rehearsal_supervisor')
    matching = " FROM pg_stat_activity WHERE datname=current_database() AND usename=current_user AND application_name='" + name + "' AND backend_type='client backend'"
    require(ctl.query('SELECT count(*)' + matching) == '0', 'Tagged migration connection already exists')
    def interrupted(_number, _frame):
        raise RuntimeError('Rehearsal supervisor interrupted')
    signal.signal(signal.SIGTERM, interrupted)
    action = 'live-check-worker' if live else 'final-dump' if final else 'dump'
    job = sp.Popen(guarded([sys.executable, str(Path(__file__).resolve()), action, tag]),
                   stdin=sp.DEVNULL)
    try:
        while job.poll() is None:
            if not guard_ready():
                ctl.query('SELECT pg_terminate_backend(pid,3000)' + matching, timeout=10)
                require(ctl.query('SELECT count(*)' + matching, timeout=10) == '0', 'Tagged cancellation not confirmed')
                raise RuntimeError('Snapshot interrupted by CPU guard; use a fresh attempt after recovery')
            time.sleep(.15)
        require(job.returncode == 0, 'Snapshot did not finish')
    finally:
        if job.poll() is None:
            job.terminate()
        # Do not signal a PostgreSQL OS process. Only this run's SQL sessions can match.
        ctl.query('SELECT pg_terminate_backend(pid,3000)' + matching, timeout=10)


def compress(directory):
    require_task()
    source=json.loads((directory/'source.json').read_text())
    archive=directory/'clarin.dump'
    require(digest(archive)==source['archive_sha256'], 'Archive no longer matches its snapshot')
    target=directory/'clarin.dump.zst'
    marker=directory/'transport.json'
    if target.is_file() and marker.is_file():
        require(digest(target)==json.loads(marker.read_text())['zstd_sha256'], 'Existing transport differs')
        return
    require(not target.exists() and not marker.exists(), 'Incomplete transport preparation; inspect the private files')
    started=time.monotonic()
    partial=directory/('compress-'+str(time.monotonic_ns())+'.partial')
    with partial.open('xb') as stream:
        sp.run(['zstd','-q','--single-thread','-1','-c','--',str(archive)],stdout=stream,stderr=sp.DEVNULL,check=True)
    report={'codec':'zstd-1-single-thread','zstd_bytes':partial.stat().st_size,'zstd_sha256':digest(partial),
            'raw_sha256':source['archive_sha256'],'compression_seconds':time.monotonic()-started}
    partial.rename(target)
    save(marker,report)
    print(json.dumps({k:report[k] for k in ('zstd_bytes','compression_seconds')}),flush=True)


def send(directory, compressed=False):
    require_task()
    require(not sys.stdout.isatty(), 'Binary transfer requires a private pipe')
    for name in ZSTD_FILES if compressed else FILES:
        file = directory / name
        require(file.is_file() and not file.is_symlink(), 'Snapshot file unavailable')
        stream = sys.stdout.buffer
        stream.write(file.stat().st_size.to_bytes(8, 'big'))
        with file.open('rb') as source:
            shutil.copyfileobj(source, stream, length=256*1024)
    sys.stdout.buffer.flush()


def receive(directory, compressed=False):
    require_task()
    files=ZSTD_FILES if compressed else FILES
    limits={'source.json':16384,'inventory.json':32*1024**2,'clarin.dump':8*1024**3,
            'transport.json':16384,'clarin.dump.zst':8*1024**3}
    for name in files:
        maximum=limits[name]
        target = directory / name
        size = sys.stdin.buffer.read(8)
        require(len(size) == 8, 'Transfer header truncated')
        remaining = int.from_bytes(size,'big')
        require(0 < remaining <= maximum and remaining + 5*1024**3 < shutil.disk_usage(directory).free,
                'Transfer size or free space invalid')
        partial = directory / (name + '.partial')
        saved = target if target.exists() else partial
        require(not target.is_symlink() and not partial.is_symlink() and (not saved.exists() or saved.is_file()),
                'Destination file is unsafe')
        # Compare every existing byte before appending after an interrupted
        # transfer. Completed artifacts are never overwritten by a retry.
        previous = saved.stat().st_size if saved.exists() else 0
        require(previous <= remaining and (saved != target or previous == remaining),
                'Destination file already exists with different metadata')
        if saved.exists():
            with saved.open('rb') as existing:
                while previous:
                    length = min(previous,256*1024)
                    require(sys.stdin.buffer.read(length) == existing.read(length),
                            'Destination file already exists with different bytes')
                    previous -= length
                    remaining -= length
        if saved == target:
            continue
        with partial.open('ab') as output:
            while remaining:
                chunk = sys.stdin.buffer.read(min(remaining, 256*1024))
                require(chunk, 'Transfer truncated')
                output.write(chunk)
                remaining -= len(chunk)
        if name not in ('source.json','transport.json'):
            report = json.loads((directory/'source.json').read_text())
            expected = (json.loads((directory/'transport.json').read_text())['zstd_sha256']
                        if name=='clarin.dump.zst' else report['archive_sha256' if name=='clarin.dump' else 'inventory_sha256'])
            if digest(partial) != expected:
                partial.rename(directory / (name + '.invalid-' + str(time.monotonic_ns())))
                raise RuntimeError('Received artifact does not match its digest')
        partial.rename(target)
    require(not sys.stdin.buffer.read(1), 'Unexpected data after archive')
    report = json.loads((directory / 'source.json').read_text())
    if compressed:
        transport=json.loads((directory/'transport.json').read_text())
        frame=directory/'clarin.dump.zst'
        require(transport['codec']=='zstd-1-single-thread' and transport['zstd_bytes']==frame.stat().st_size
                and digest(frame)==transport['zstd_sha256'] and transport['raw_sha256']==report['archive_sha256'],
                'Compressed transport checksum differs')
        started=time.monotonic()
        raw=directory/('decoded-'+str(time.monotonic_ns())+'.partial')
        with raw.open('xb') as stream:
            sp.run(['zstd','-q','--single-thread','-d','-c','--',str(frame)],stdout=stream,stderr=sp.DEVNULL,check=True)
        require(raw.stat().st_size==report['archive_bytes'] and digest(raw)==report['archive_sha256'],
                'Decoded archive checksum differs')
        archive=directory/'clarin.dump'
        if archive.exists():
            require(not archive.is_symlink() and digest(archive)==report['archive_sha256'], 'Different backup already exists')
            raw.unlink()
        else:
            raw.rename(archive)
        if not (directory/'received-zstd.json').exists():
            save(directory/'received-zstd.json',{'digests_match':True,'decode_verify_seconds':time.monotonic()-started})
    require(digest(directory / 'clarin.dump') == report['archive_sha256'] and
            digest(directory / 'inventory.json') == report['inventory_sha256'], 'Archive transfer digest differs')
    if not (directory/'received.json').exists():
        save(directory / 'received.json', {'digests_match':True, 'finished':time.time()})
    print('Private transfer verified')


def verify_restoration(directory, pg, manifest, actual, volume, final, timings):
    expected = json.loads((directory/'inventory.json').read_text())
    if normalize_inventory(actual) != normalize_inventory(expected):
        if not (directory/'restored-inventory.json').exists():
            save(directory/'restored-inventory.json', actual)
        raise RuntimeError('Restored inventory differs; retain the clone for diagnosis')
    require(all(row[-1] is True for row in actual if row[0]=='sequence_safe'),
            'Restored sequence next value could conflict; investigate before cutover')
    if final:
        require(sequence_positions(pg) == manifest['frozen_sequence_positions'],
                'Restored sequence positions differ from quiescent source')
    require(bootstrap_matches(pg, manifest['bootstrap_sha256']), 'Restored bootstrap identity differs')
    protected = ('public.offline_v4_grants', 'public.offline_v5_grant_policies')
    offline = {r[1]: r[2] for r in actual if r[0]=='rows' and r[1] in protected}
    require(all(offline.get(key,0)>0 for key in protected), 'Missing restored offline grants or policies')
    report={'verified': True, 'table_counts': sum(r[0]=='rows' for r in actual),
            'final_candidate':final, 'volume':volume,
            'account_distributions': sum(r[0]=='accounts' for r in actual), 'inventory_items':len(actual),
            'bootstrap_identity_matches':True, 'offline_grants_and_policies_match':True,
            **timings, 'new_database_bytes':int(pg.query('SELECT pg_database_size(current_database())'))}
    if final:
        report['vault']=continuity.vault_coverage(pg,staged_backend_configuration())
        report['preopen_campaigns']=continuity.compare(expected,actual)
    references=Path(__file__).with_name('media_references.sql')
    if references.is_file():
        try:
            counts={}
            for line in pg.query(references.read_text(),timeout=900).splitlines():
                table,*values=line.split('|')
                require(len(values)==4 and all(v.isdigit() for v in values), 'Invalid URL count result')
                counts[table]=[int(v) for v in values]
            require(counts, 'Empty media URL inventory')
            totals=list(map(sum,zip(*counts.values())))
            save(directory/'media-reference-counts.json',{'by_table':counts,'totals':totals})
            report['media_reference_totals']=totals
        except (RuntimeError,sp.SubprocessError):
            # Keep database verification independent of an optional report.
            report['media_reference_check']='pending'
    refs=object_references(pg)
    save(directory/'object-references.json',refs)
    report['catalog_object_keys']=len(refs)
    report['active_catalog_object_keys']=sum(bool(v['active']) for v in refs.values())
    save(directory/'restore.json',report)
    print(json.dumps(report),flush=True)


def staged_backend_configuration():
    path=Path('/etc/clarin/validation/production/backend.env')
    require(path.resolve()==path and path.is_file() and path.stat().st_uid==0 and path.stat().st_mode & 0o077 == 0,
            'Private staged application configuration required')
    return dict(line.split('=',1) for line in path.read_text().splitlines() if '=' in line)


def audit_backup_links(directory, pg):
    sql=Path(__file__).with_name('postgres_backup_links.sql').read_text()
    try:
        output=pg.query(sql,timeout=1800)
    except sp.CalledProcessError as error:
        match=re.search(r'ERROR:\s*([0-9A-Z]{5}):',error.stderr or '')
        raise RuntimeError('Content audit SQLSTATE '+(match.group(1) if match else 'unknown')) from None
    records=[json.loads(line) for line in output.splitlines()]
    scopes={r[1]:r[2:] for r in records if r[0]=='scope'}
    require({'messages','chats','campaigns','campaign_attachments','media_assets','storage_objects'}<=scopes.keys(),
            'Historical contents scan missed a mandatory relation')
    labels=('mention','s3_uri','known_s3_host_path','virtual_bucket_host','bucket_selector','http_bucket_path','relative_path')
    counts=[r for r in records if r[0]=='count']
    require(all(len(r)==4+len(labels) and all(isinstance(n,int) and n>=0 for n in r[4:]) for r in counts),
            'Invalid aggregate content evidence')
    inventory=json.loads((directory/'inventory.json').read_text())
    rows=sum(r[2] for r in inventory if r[0]=='rows' and r[1].startswith('public.') and r[1][7:] in scopes)
    summary={'tables':len(scopes),'source_rows':rows,'fields':sum(n[0] for n in scopes.values()),
             'json_fields':sum(n[1] for n in scopes.values()),'array_fields':sum(n[2] for n in scopes.values()),
             'field_value_counts':{name:sum(r[4+i] for r in counts) for i,name in enumerate(labels)}}
    save(directory/('backup-link-audit-'+str(time.time_ns())+'.json'),
         {'summary':summary,'fields':labels,'counts':counts,'scope':scopes})
    print(json.dumps(summary),flush=True)


def verify_previous_rehearsal(directory, tag, continuity_only=False, backup_links=False):
    require_task()
    require((directory/'restore.json').exists()==(continuity_only or backup_links), 'Unexpected rehearsal checkpoint')
    require((directory/'received.json').is_file() and (directory/'restored-inventory.json').is_file(),
            'A completed restore with retained inventory is required')
    container = 'clarin-pg-rehearsal-' + tag
    volume = container + '-data'
    info = json.loads(docker('inspect', container))[0]
    require(info['State']['Status']=='exited' and info['HostConfig']['NetworkMode']=='none'
            and info['HostConfig']['CgroupParent']=='clarinbuild.slice' and info['Image']==CLUSTER_IMAGE
            and info['Config']['Labels'].get('com.clarin.rehearsal')==tag
            and any(m.get('Name')==volume and m.get('Destination')=='/var/lib/postgresql/data' for m in info['Mounts']),
            'Expected stopped isolated rehearsal cluster')
    manifest=json.loads((directory/'source.json').read_text())
    require(not manifest.get('final_frozen_source',False), 'Use only on a rehearsal clone')
    first_check=(directory/'restored-inventory.json').stat().st_mtime
    begin_restore=(directory/'restore.stderr').stat().st_mtime
    timings={'restore_and_first_inventory_seconds':round(first_check-begin_restore,1)}
    docker('start',container)
    try:
        pg=PG(container,'clarin_rehearsal_recheck',db='clarin_restored')
        for _ in range(60):
            if sp.run(pg.cmd('pg_isready','-q','-U',PG_ROLE,'-d',pg.database),env=pg.env).returncode==0:
                break
            time.sleep(.5)
        else:
            raise RuntimeError('Retained rehearsal did not become ready')
        require(pg.query("SELECT current_database()='clarin_restored' AND current_user='clarin'")=='t',
                'Unexpected rehearsal database')
        if backup_links:
            audit_backup_links(directory,pg)
        elif continuity_only:
            before=continuity.read(pg)
            report=continuity.compare(before,continuity.read(pg))
            report.update(continuity.vault_coverage(pg,staged_backend_configuration()))
            require(not any(report[k] for k in continuity.ALERTS), 'Rehearsal continuity mismatch')
            save(directory/('continuity-rehearsal-'+str(time.time_ns())+'.json'),report)
            print(json.dumps(report),flush=True)
        else:
            actual=json.loads((directory/'restored-inventory.json').read_text())
            verify_restoration(directory,pg,manifest,actual,volume,False,timings)
    finally:
        docker('stop','--time','30',container)


def restore(directory, tag, final=False):
    require_task()
    require((directory / 'received.json').is_file(), 'Verified transfer required')
    require(not (directory / 'restore.json').exists(), 'Rehearsal was already verified')
    manifest = json.loads((directory/'source.json').read_text())
    if final:
        require(manifest.get('final_frozen_source') is True and tag.startswith('final'),
                'Final candidate requires an identified snapshot from a quiescent production source')
    container = ('clarin-pg-candidate-' if final else 'clarin-pg-rehearsal-') + tag
    volume = 'clarin_migration_postgres_data' if final else container + '-data'
    existing = docker('volume','ls','--format','{{.Name}}').splitlines()
    names = docker('ps','-a','--format','{{.Names}}').splitlines()
    require(volume not in existing and container not in names, 'Rehearsal resources already exist; preserve them')
    app = PG(NEW_PG,'clarin_rehearsal_preflight')
    require(app.query("SELECT current_database()='clarin' AND current_user='clarin'") == 't',
            'Destination database identity mismatch')
    started = time.monotonic()
    docker('volume','create','--label','com.clarin.rehearsal='+tag,volume)
    docker('run','--detach','--name',container,'--label','com.clarin.rehearsal='+tag,
           '--network','none','--pull','never','--restart','no','--cgroup-parent','clarinbuild.slice',
           '--memory','1g','--cpus','.35','--env-file','/etc/clarin/validation/postgres.env',
           '--mount','type=volume,source='+volume+',target=/var/lib/postgresql/data',
           CLUSTER_IMAGE,'postgres','-c','listen_addresses=','-c','autovacuum=off')
    try:
        pg = PG(container,'clarin_rehearsal_restore',db='postgres')
        # End of initialization, after the entrypoint's temporary postmaster exits.
        pid=docker('inspect','-f','{{.State.Pid}}',container)
        for _ in range(240):
            if Path('/proc',pid,'comm').read_text().strip()=='postgres':
                if sp.run(pg.cmd('pg_isready','-q','-U',PG_ROLE,'-d','postgres'),env=pg.env).returncode==0:
                    break
            time.sleep(.5)
        else:
            raise RuntimeError('Isolated PostgreSQL initialization timed out')
        if final:
            # Fresh volume initialized from destination postgres.env creates the
            # production-named database. Never alter/drop an existing database.
            pg.database=DB
            require(pg.query("SELECT current_database()='clarin' AND NOT EXISTS (SELECT FROM pg_class c "
                             "JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' "
                             "AND c.relkind IN ('r','p','m','v','S'))") == 't', 'Candidate database is not empty')
        else:
            pg.query("CREATE DATABASE clarin_restored OWNER clarin TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE 'en_US.utf8' LC_CTYPE 'en_US.utf8';")
            pg.database = 'clarin_restored'
        begin_restore = time.monotonic()
        with (directory/'clarin.dump').open('rb') as stream, (directory/'restore.stderr').open('xb') as errors:
            sp.run(pg.cmd('pg_restore','-w','-U',PG_ROLE,'-d',pg.database,'--exit-on-error','--single-transaction'),
                   env=pg.env,stdin=stream,stdout=sp.DEVNULL,stderr=errors,check=True)
        restored = time.monotonic()
        actual = inventory(pg,with_continuity=final)
        timings={'restore_seconds':restored-begin_restore, 'verification_seconds':time.monotonic()-restored,
                 'total_seconds':time.monotonic()-started}
        verify_restoration(directory,pg,manifest,actual,volume,final,timings)
    finally:
        # This is the run-specific unnetworked clone. Preserve its volume for inspection.
        docker('stop','--time','30',container)


def live_continuity(directory, tag):
    require_task()
    database_quota(NEW_PG)
    verified=json.loads((directory/'restore.json').read_text())
    require(tag.startswith('final') and verified.get('final_candidate') and verified.get('verified'),
            'A verified final candidate is required')
    info=json.loads(docker('inspect',NEW_PG))[0]
    require(any(v.get('Name')==verified['volume'] and v.get('Destination')=='/var/lib/postgresql/data'
                for v in info['Mounts']), 'Live database is not the verified production volume')
    pg=PG(NEW_PG,'clarin_cutcheck_'+tag)
    baseline=json.loads((directory/'inventory.json').read_text())
    current=continuity.read(pg)
    result=continuity.compare(baseline,current)
    config=dict(v.split('=',1) for v in json.loads(docker('inspect','-f','{{json .Config.Env}}','clarin-validation-backend')) if '=' in v)
    result.update(continuity.vault_coverage(pg,config))
    save(directory/('continuity-live-'+str(time.time_ns())+'.json'),result)
    print(json.dumps(result),flush=True)
    require(not any(result[k] for k in continuity.ALERTS), 'Continuity evidence needs operator review')


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action',choices=('snapshot','dump','send','receive','compress','send-zstd','receive-zstd',
                                         'restore','verify-rehearsal','final-snapshot','final-dump','restore-candidate',
                                         'check-rehearsal','check-backup-links','check-live','live-check-worker'))
    parser.add_argument('tag',help='Unique lowercase identifier for this rehearsal')
    args=parser.parse_args()
    require(re.fullmatch('[a-z0-9]{4,24}',args.tag), 'Invalid rehearsal identifier')
    require(HOST==(ORIGIN if args.action in ('snapshot','dump','send','compress','send-zstd','final-snapshot','final-dump') else DESTINATION),
            'Unexpected VPS for this action')
    require(os.geteuid()==0,'Run through the verified root SSH alias')
    os.umask(0o077)
    directory=private_dir(private_dir(BASES[HOST]/'postgres')/args.tag)
    if args.action in ('snapshot','final-snapshot'): supervise(directory,args.tag,args.action=='final-snapshot')
    elif args.action in ('dump','final-dump'): dump(directory,args.tag,args.action=='final-dump')
    elif args.action=='check-live': supervise(directory,args.tag,live=True)
    elif args.action=='live-check-worker': live_continuity(directory,args.tag)
    elif args.action=='compress': compress(directory)
    elif args.action in ('send','send-zstd'): send(directory,args.action=='send-zstd')
    elif args.action in ('receive','receive-zstd'): receive(directory,args.action=='receive-zstd')
    elif args.action in ('verify-rehearsal','check-rehearsal','check-backup-links'):
        verify_previous_rehearsal(directory,args.tag,args.action=='check-rehearsal',args.action=='check-backup-links')
    else: restore(directory,args.tag,args.action=='restore-candidate')


if __name__=='__main__':
    try:
        main()
    except Exception as error:
        # PG and Docker errors can include role names, statements, auth or data.
        print(str(error) if type(error) is RuntimeError else 'PostgreSQL rehearsal error: '+type(error).__name__,file=sys.stderr)
        sys.exit(1)
