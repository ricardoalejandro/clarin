#!/usr/bin/env python3
"""Guard the dedicated production cgroup during the Portainer startup."""
import argparse
from contextlib import contextmanager
import fcntl
import json
import math
import os
from pathlib import Path
import re
import socket
import subprocess as sp
import sys
import time
if not Path(__file__).with_name('cpu_guard.py').is_file():
    sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'validation'))
from cpu_guard import effective_quota_argument

PRIMARY=Path('/run/clarin-validation-migrate-01')
CG=Path('/sys/fs/cgroup/clarinvalidation.slice')
SERVICES={'backend','frontend','postgres','redis','minio','task-preview-worker','codex-bridge','offline-signer'}
HERE=Path(__file__).resolve()
MAX_SAMPLE_AGE=.85


def budget_rejection(current,requested,ceiling,stable_since,last_change,now):
    if type(requested) is not int or not 1<=requested<=ceiling:
        return 'outside_saved_startup_ceiling'
    if requested<=current:
        return None
    if requested-current>20:
        return 'maximum_increase_twenty_points'
    if stable_since is None or now-stable_since<60 or now-last_change<60:
        return 'continuous_minute_below_forty_required'
    return None


def need(ok,message):
    if not ok:
        raise RuntimeError(message)


def command(*args,timeout=8):
    return sp.check_output(args,stderr=sp.DEVNULL,text=True,timeout=timeout).strip()


def persist(path,data):
    tmp=path.with_suffix('.'+str(os.getpid())+'.tmp')
    tmp.write_text(json.dumps(data))
    os.replace(tmp,path)


def notify(value):
    dest=os.getenv('NOTIFY_SOCKET')
    if dest:
        with socket.socket(socket.AF_UNIX,socket.SOCK_DGRAM) as s:
            s.connect(('\0'+dest[1:]) if dest.startswith('@') else dest)
            s.sendall(value.encode())


class Guard:
    def __init__(self,simulation):
        self.sim=simulation
        self.name='guardsim' if simulation else 'production'
        self.slice='clarinvalidation-'+self.name+'.slice'
        self.group=CG/self.slice
        self.unit='clarin-startup-guard-'+self.name
        self.run=Path('/run')/self.unit
        self.boot_dropin=Path('/etc/systemd/system')/(self.slice+'.d')/'91-clarin-migration-boot-fence.conf'
        self.project='clarin-startup-simulation' if simulation else 'clarin'
        self.allowed={'probe'} if simulation else SERVICES

    def read(self,name):
        return json.loads((self.run/name).read_text())

    def freeze(self,on):
        (self.group/'cgroup.freeze').write_text('1' if on else '0')

    def populated(self):
        return dict(l.split() for l in (self.group/'cgroup.events').read_text().splitlines())['populated']=='1'

    def limits(self):
        return {name:(self.group/name).read_text().strip() for name in ('cpu.max','cpu.max.burst','cgroup.freeze')}

    def cap(self,percent):
        command('systemctl','set-property','--runtime',self.slice,'CPUQuota='+str(percent)+'%')
        (self.group/'cpu.max.burst').write_text('0')
        need(self.capped(percent),'Kernel did not apply startup quota')

    def boot_fence(self,install):
        # On this boot the permit is present. On a reboot /run is empty and
        # systemd refuses to activate this slice; Docker's other slices start
        # independently. The marker is scoped to this controller's slice.
        content='[Unit]\nAssertPathExists='+str(self.run/'boot-permit')+'\n'
        if install:
            self.boot_dropin.parent.mkdir(parents=True,exist_ok=True)
            need(not self.boot_dropin.is_symlink() and not self.boot_dropin.exists(),
                 'An interrupted boot fence exists; reconcile before rearming')
            (self.run/'boot-permit').touch()
            with self.boot_dropin.open('x') as stream:
                stream.write(content)
        elif self.boot_dropin.exists():
            need(not self.boot_dropin.is_symlink() and self.boot_dropin.read_text()==content,
                 'Unexpected boot fence; refusing to remove it')
            self.boot_dropin.unlink()

    def capped(self,percent):
        quota,period=(self.group/'cpu.max').read_text().split()
        return quota!='max' and int(quota)*100<=int(period)*percent and (self.group/'cpu.max.burst').read_text().strip()=='0'

    def observed(self):
        now=time.monotonic()
        try:
            s=json.loads((PRIMARY/'state.json').read_text())
            need(0<=now-s['monotonic']<=MAX_SAMPLE_AGE and s['latest'] is not None,'Stale primary measurement')
            mode=s['mode']
            need(mode in ('running','paused','stopped'),'Primary guard is unavailable')
            cpu=float(s['latest']['cpu'])
            need(math.isfinite(cpu) and 0<=cpu<=100 and 0<s['latest']['interval']<=1,'Invalid primary CPU sample')
            if self.sim and (self.run/'inject').is_file():
                injected=(self.run/'inject').read_text().strip()
                if injected=='lost':
                    raise ValueError('Synthetic expired measurement')
                cpu=max(cpu,float(injected))
            level='hard' if mode=='stopped' or cpu>=60 else 'pause' if mode=='paused' or cpu>=55 else 'run'
            return level,cpu
        except (ValueError,KeyError,RuntimeError,OSError):
            return 'hard',100.0

    def docker_ids(self):
        ids=command('docker','ps','-a','-q','--no-trunc','--filter','label=com.docker.compose.project='+self.project,timeout=1)
        if not ids:
            return {}
        fmt=('{{.Id}} {{.HostConfig.CgroupParent}} {{index .Config.Labels "com.docker.compose.service"}} '
             '{{.State.Status}} {{.HostConfig.RestartPolicy.Name}} {{if index .State "Health"}}{{.State.Health.Status}}{{else}}-{{end}}')
        lines=command('docker','inspect','-f',fmt,*ids.splitlines(),timeout=1).splitlines()
        members={}
        for line in lines:
            cid,parent,service,state,restart,health=line.split()
            if parent!=self.slice:
                continue
            need(service in self.allowed and re.fullmatch('[a-f0-9]{64}',cid),'Unexpected production service')
            members[cid]=(service,state,restart,health)
        return members

    def scope_ids(self):
        members=set()
        for entry in self.group.iterdir():
            if not entry.is_dir():
                continue
            match=re.fullmatch(r'docker-([a-f0-9]{64})\.scope',entry.name)
            need(match,'Unexpected cgroup in dedicated slice')
            members.add(match.group(1))
        return members

    @contextmanager
    def policy_lock(self):
        with (self.run/'policy.lock').open('a') as stream:
            fcntl.flock(stream,fcntl.LOCK_EX)
            yield

    def ensure_no_restart(self,members):
        for cid,(_,status,policy,_) in members.items():
            if status in ('dead','removing'):
                continue
            original=self.run/('policy-'+cid)
            protected=self.run/('protected-'+cid)
            if policy=='no' and original.is_file() and protected.is_file():
                continue
            if not original.exists():
                need(policy=='unless-stopped','Unexpected initial restart policy')
                persist(original,{'name':policy})
            if policy!='no':
                command('docker','update','--restart=no',cid,timeout=2)
            need(command('docker','inspect','-f','{{.HostConfig.RestartPolicy.Name}}',cid,timeout=1)=='no',
                 'Docker did not suppress automatic restart')
            protected.touch()

    def protect(self):
        with self.policy_lock():
            if not (self.run/'releasing').exists():
                self.ensure_no_restart(self.docker_ids())

    def restore_policies(self,members):
        for cid,(_,_,policy,_) in members.items():
            original=self.run/('policy-'+cid)
            need(original.is_file(),'Cannot restore an unrecorded restart policy')
            expected=json.loads(original.read_text())['name']
            # Invalidate kernel-kill eligibility before giving Docker control.
            (self.run/('protected-'+cid)).unlink(missing_ok=True)
            if policy!=expected:
                command('docker','update','--restart='+expected,cid,timeout=3)
            need(command('docker','inspect','-f','{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.RestartPolicy.MaximumRetryCount}}',
                         cid,timeout=1)==expected+' 0',
                 'Original restart policy did not restore')

    def hard_stop_members(self):
        need((self.group/'cgroup.freeze').read_text().strip()=='1','Hard-stop requires the closed startup gate')
        with self.policy_lock():
            # Only scopes whose Docker policy was confirmed "no" may be killed
            # independently of a healthy Docker daemon. A newborn scope whose
            # policy is still unknown stays frozen until the engine confirms it.
            for cid in self.scope_ids():
                if (self.run/('protected-'+cid)).is_file():
                    kill=self.group/('docker-'+cid+'.scope')/'cgroup.kill'
                    if kill.exists():
                        kill.write_text('1')
            members=self.docker_ids()
            need(self.scope_ids()<=set(members),'Unrecognized Docker scope')
            self.ensure_no_restart(members)
            live=[cid for cid,(_,state,_,_) in members.items() if state not in ('exited','dead','created')]
            if live:
                command('docker','stop','--timeout','0',*live,timeout=3)

    def arm(self):
        need(self.observed()[0]=='run','Primary CPU guard must be running')
        need(not self.boot_dropin.exists() and not self.boot_dropin.is_symlink(),'An earlier boot fence needs reconciliation')
        if self.run.exists():
            closed=(self.run/'released.json').is_file() or (self.run/'aborted.json').is_file()
            unarmed=not (self.run/'original.json').exists() and not (self.run/'state.json').exists()
            need((closed or unarmed) and not self.active() and (not self.group.exists() or not self.populated()),
                 'Startup guard already exists; inspect its state')
            self.run.rename(self.run.with_name(self.run.name+'-finished-'+str(time.time_ns())))
        need(not self.group.exists() or not self.populated(),'Startup slice must be empty before deployment')
        self.run.mkdir(mode=0o700)
        (self.run/'boot-permit').touch()
        command('systemctl','start',self.slice)
        need(not self.populated() and not self.scope_ids(),'Unexpected member before deployment')
        original=self.limits()
        need(original['cgroup.freeze']=='0','Startup slice was previously frozen')
        dropin=Path('/run/systemd/system.control')/(self.slice+'.d')/'50-CPUQuota.conf'
        persist(self.run/'original.json',{'limits':original,
            'systemd_quota':command('systemctl','show','-p','CPUQuotaPerSecUSec','--value',self.slice),
            'runtime_dropin':dropin.read_text() if dropin.is_file() else None,
            'boot_dir_existed':self.boot_dropin.parent.is_dir(),'runtime_dir_existed':dropin.parent.is_dir()})
        try:
            self.boot_fence(True)
            first,_=original['cpu.max'].split()
            period=int(original['cpu.max'].split()[1])
            budget=20 if first=='max' else min(20,int(first)*100//period)
            need(budget>=2,'Original quota too low for supervised startup')
            self.freeze(True)
            self.cap(budget)
            persist(self.run/'state.json',{'mode':'starting','budget':budget,'monotonic':time.monotonic()})
            self.start_monitor()
            self.ready()
        except BaseException:
            self.freeze(True)
            if not self.populated():
                command('systemctl','stop',self.unit) if self.active() else None
                self.original()
                persist(self.run/'aborted.json',{'empty':True})
            raise

    def start_monitor(self):
        prefix=[sys.executable,str(HERE)]+(['--simulation'] if self.sim else [])
        post='ExecStopPost='+' '.join(prefix+['failsafe'])
        command('systemd-run','--quiet','--collect','--unit',self.unit,'--property=Type=notify',
                '--property=NotifyAccess=main','--property=WatchdogSec=750ms','--property=WatchdogSignal=SIGKILL',
                '--property=TimeoutStopSec=15s',
                '--property=TimeoutAbortSec=1s','--property='+post,*prefix,'watch')

    def handoff(self):
        """Replace the monitor under an independently watched, closed kernel gate."""
        state=self.read('state.json')
        need(self.active() and state['mode'] in ('running','paused') and self.observed()[0]!='hard'
             and not (self.run/'releasing').exists(),'Startup monitor cannot be handed over now')
        need(not (self.run/'handoff.json').exists(),'Previous monitor handoff requires inspection')
        token=time.monotonic_ns()
        opened=time.monotonic()
        marker=self.run/'handoff.json'
        def stage(value):
            persist(marker,{'token':token,'stage':value,'started':opened,'budget':state['budget']})
        stage('preparing')
        prefix=[sys.executable,str(HERE)]+(['--simulation'] if self.sim else [])
        post='ExecStopPost='+' '.join(prefix+['standby-end'])
        command('systemd-run','--quiet','--collect','--unit',self.unit+'-handoff',
                '--property=Type=notify','--property=NotifyAccess=main','--property=WatchdogSec=750ms',
                '--property=WatchdogSignal=SIGKILL','--property=TimeoutStopSec=12s','--property='+post,*prefix,'standby')
        stage('holding')
        self.freeze(True)
        for _ in range(40):
            if 'frozen 1' in (self.group/'cgroup.events').read_text(): break
            time.sleep(.025)
        need('frozen 1' in (self.group/'cgroup.events').read_text() and self.standby_fresh(token),'Standby did not fence the slice')
        command('systemctl','stop',self.unit)
        need(self.standby_fresh(token) and not self.active(),'Standby protection lost during handoff')
        current=self.read('state.json')
        trip=self.read('handoff-trip.json')['mode'] if (self.run/'handoff-trip.json').exists() else None
        mode=trip or ('paused' if current['mode']=='paused' else 'starting')
        primary=json.loads((PRIMARY/'state.json').read_text())
        events=[json.loads(s) for s in (self.run/'events.jsonl').read_text().splitlines() if s]
        last_change=events[-1]['monotonic'] if events else opened
        stable=primary.get('stable_since')
        inherited=max(stable,last_change) if stable is not None else None
        current.update(mode=mode,monotonic=time.monotonic(),handoff_token=token,
                       inherited_stable=inherited,inherited_last_change=last_change)
        persist(self.run/'state.json',current)
        stage('starting-new')
        for attempt in range(6):
            try:
                self.start_monitor()
                break
            except sp.CalledProcessError:
                if self.active() or attempt==5:
                    raise
                time.sleep(.15)
        after=self.read('state.json')
        need(after.get('budget_api')==1 and self.active(),'New live monitor did not acknowledge ownership')
        stage('complete')
        print(json.dumps({'live_monitor_replaced':True,'seconds':round(time.monotonic()-opened,3),
                          'mode':after['mode'],'budget':after['budget']}),flush=True)

    def standby_fresh(self,token):
        try:
            ping=self.read('standby-heartbeat.json')
            return ping['token']==token and 0<=time.monotonic()-ping['monotonic']<=.5
        except (OSError,KeyError,ValueError):
            return False

    def standby(self):
        while True:
            request=self.read('handoff.json')
            now=time.monotonic()
            stage=request['stage']
            if stage=='complete':
                return
            level,_=self.observed()
            if level=='hard' or now-request['started']>15 or not self.capped(request['budget']):
                self.freeze(True)
                persist(self.run/'handoff-trip.json',{'mode':'stopped'})
                self.hard_stop_members()
                raise RuntimeError('Handoff closed after guard or deadline failure')
            if level=='pause':
                self.freeze(True)
                if not (self.run/'handoff-trip.json').exists():
                    persist(self.run/'handoff-trip.json',{'mode':'paused'})
            if stage=='holding':
                self.freeze(True)
            persist(self.run/'standby-heartbeat.json',{'token':request['token'],'monotonic':now})
            notify('READY=1\nWATCHDOG=1')
            time.sleep(.05)

    def standby_end(self):
        if self.read('handoff.json')['stage']=='complete' and self.active():
            return
        self.freeze(True)
        self.hard_stop_members()

    def rearm(self):
        need(not self.active() and (self.run/'last-stop.json').exists() and not (self.run/'released.json').exists(),
             'Only an interrupted watcher can be rearmed')
        need((self.group/'cgroup.freeze').read_text().strip()=='1','Interrupted workloads were not fenced')
        state=self.read('state.json')
        state.update(mode='stopped',cool_since=None)
        persist(self.run/'state.json',state)
        self.start_monitor()

    def recover_boot(self):
        need(not self.run.exists() and self.boot_dropin.is_file() and not self.docker_ids(),
             'Withdraw all interrupted production containers before recovering an empty reboot-fenced slice')
        need(not self.group.exists() or not self.populated(),'Reboot-fenced slice is populated')
        need(self.observed()[0]=='run','Restore the primary CPU monitor before recovering the startup fence')
        self.boot_fence(False)
        self.arm()

    def active(self):
        return sp.run(['systemctl','is-active','--quiet',self.unit],timeout=3).returncode==0

    def original(self):
        snapshot=self.read('original.json')
        orig=snapshot['limits']
        arg=effective_quota_argument(snapshot['systemd_quota'])
        command('systemctl','set-property','--runtime',self.slice,'CPUQuota='+arg)
        dropin=Path('/run/systemd/system.control')/(self.slice+'.d')/'50-CPUQuota.conf'
        if snapshot['runtime_dropin'] is None:
            dropin.unlink(missing_ok=True)
        elif dropin.read_text()!=snapshot['runtime_dropin']:
            dropin.write_text(snapshot['runtime_dropin'])
        for name in ('cpu.max','cpu.max.burst','cgroup.freeze'):
            (self.group/name).write_text(orig[name])
        need(self.limits()==orig and command('systemctl','show','-p','CPUQuotaPerSecUSec','--value',self.slice)==snapshot['systemd_quota'],
             'Original cgroup limits did not restore')
        self.boot_fence(False)
        for path,prior in ((self.boot_dropin.parent,snapshot['boot_dir_existed']),(dropin.parent,snapshot['runtime_dir_existed'])):
            if not prior and path.is_dir() and not any(path.iterdir()):
                path.rmdir()

    def ready(self,protected=True):
        state=self.read('state.json')
        need(self.active() and state['mode']=='running' and 0<=time.monotonic()-state['monotonic']<=1
             and self.observed()[0]=='run' and (self.group/'cgroup.freeze').read_text().strip()=='0',
             'Startup guard not ready to admit production')
        quota,period=self.limits()['cpu.max'].split()
        need(quota!='max' and int(quota)*100<=int(period)*state['budget'],'Startup quota missing')
        if protected:
            need(all((self.run/('protected-'+cid)).is_file() for cid in self.scope_ids()),
                 'New startup scopes are awaiting confirmed Docker restart protection')

    def watch(self):
        checkpoint=self.read('state.json')
        mode=checkpoint['mode']
        budget=checkpoint['budget']
        stable_since=checkpoint.get('inherited_stable')
        last_change=checkpoint.get('inherited_last_change',time.monotonic())
        original,period=self.read('original.json')['limits']['cpu.max'].split()
        ceiling=30 if original=='max' else min(30,int(original)*100//int(period))
        cool=stable_since if mode in ('paused','stopped') else None
        stopper=None
        protector=None
        next_protect=0.
        next_stop=0.
        while True:
            now=time.monotonic()
            before=mode
            level,cpu=self.observed()
            if (self.run/'handoff.json').exists() and self.read('handoff.json')['stage']=='starting-new' and (self.run/'handoff-trip.json').exists():
                if self.read('handoff-trip.json')['mode']=='stopped': level='hard'
                elif level=='run': level='pause'
            if mode in ('paused','stopped') and (self.group/'cgroup.freeze').read_text().strip()!='1':
                level='hard'
                self.freeze(True)
            if not self.capped(budget):
                level='hard'
                self.freeze(True)
                self.cap(budget)
            if level=='hard':
                self.freeze(True)
                if mode!='stopped':
                    (self.run/'releasing').unlink(missing_ok=True)
                    (self.run/'resume').unlink(missing_ok=True)
                    (self.run/'release').unlink(missing_ok=True)
                    persist(self.run/'last-stop.json',{'monotonic':now})
                    cool=None
                mode='stopped'
            elif level=='pause' and mode!='stopped':
                self.freeze(True)
                if mode!='paused':
                    cool=None
                mode='paused'
            if mode in ('stopped','paused'):
                # The primary guard and startup slice share the same samples:
                # count the cooling window concurrently but require the primary
                # guard to have opened before authorizing either kind of resume.
                if cpu>=40:
                    cool=None
                elif cool is None:
                    cool=now
                recovered=level=='run' and cool is not None and now-cool>=60
                if (mode=='stopped' and now>=next_stop and (stopper is None or stopper.poll() is not None)
                        and (stopper is None or stopper.returncode!=0 or self.populated())):
                    stopper=sp.Popen([sys.executable,str(HERE)]+(['--simulation'] if self.sim else [])+['stop-members'],
                                     stdout=sp.DEVNULL,stderr=sp.DEVNULL)
                    next_stop=now+1
                if recovered and budget>1 and (mode=='paused' or ((self.run/'resume').exists() and not self.populated()
                                                       and stopper is not None and stopper.poll()==0)):
                    (self.run/'resume').unlink(missing_ok=True)
                    budget=max(1,budget//2)
                    self.cap(budget)
                    self.freeze(False)
                    mode='running'
                    cool=None
            elif mode=='starting' and level=='run':
                self.freeze(False)
                mode='running'
            if (mode=='running' and now>=next_protect and not (self.run/'releasing').exists()
                    and (protector is None or protector.poll() is not None)
                    and any(not (self.run/('protected-'+cid)).is_file() for cid in self.scope_ids())):
                protector=sp.Popen([sys.executable,str(HERE)]+(['--simulation'] if self.sim else [])+['protect'],
                                   stdout=sp.DEVNULL,stderr=sp.DEVNULL)
                next_protect=now+.5
            inherited_start=before=='starting' and mode=='running' and checkpoint.get('handoff_token') is not None
            if mode!='running' or level!='run' or cpu>=40 or (before!=mode and not inherited_start):
                stable_since=None
            elif stable_since is None:
                stable_since=now
            if before!=mode and not inherited_start:
                last_change=now
            request=self.run/'budget-request.json'
            if request.exists():
                req=self.read('budget-request.json')
                request.unlink(missing_ok=True)
                reason=budget_rejection(budget,req['budget'],ceiling,stable_since,last_change,now)
                if req['budget']>budget and cpu+(req['budget']-budget)/max(1,os.cpu_count() or 1)>=55:
                    reason='insufficient_whole_host_headroom'
                if (mode!='running' or level!='run' or not 0<=time.monotonic()-req['monotonic']<=3
                        or self.scope_ids()!=set(req['members']) or (self.run/'releasing').exists()
                        or any(not (self.run/('protected-'+c)).is_file() for c in req['members'])):
                    reason='membership_or_guard_changed'
                if reason is None:
                    notify('WATCHDOG=1')
                    self.cap(req['budget'])
                    budget=req['budget']
                    last_change=now
                persist(self.run/'budget-result.json',{'id':req['id'],'accepted':reason is None,'reason':reason,'budget':budget})
            persist(self.run/'state.json',{'mode':mode,'budget':budget,'monotonic':now,'cool_since':cool,
                                           'budget_api':1,'stable_since':stable_since,'last_change':last_change,'ceiling':ceiling})
            if mode!=before:
                with (self.run/'events.jsonl').open('a') as stream:
                    stream.write(json.dumps({'monotonic':now,'mode':mode,'budget':budget})+'\n')
            notify('READY=1\nWATCHDOG=1')
            if (self.run/'release').exists():
                req=self.read('release')
                (self.run/'release').unlink(missing_ok=True)
                if (mode=='running' and level=='run' and 0<=time.monotonic()-req['monotonic']<=2
                        and self.scope_ids()==set(req['members'])):
                    self.original()
                    persist(self.run/'released.json',{'restored':self.limits(),'monotonic':now})
                    return
            if (self.run/'cancel').exists() and not self.populated() and not self.scope_ids():
                self.original()
                persist(self.run/'released.json',{'restored':self.limits(),'cancelled':True,'monotonic':now})
                return
            time.sleep(.1)

    def failsafe(self):
        if (self.run/'released.json').exists() or (self.run/'aborted.json').exists():
            return
        self.freeze(True)
        if (self.run/'handoff.json').exists():
            h=self.read('handoff.json')
            if (h['stage']=='holding' and self.standby_fresh(h['token']) and self.observed()[0]!='hard'
                    and 'frozen 1' in (self.group/'cgroup.events').read_text()):
                return
        persist(self.run/'last-stop.json',{'monotonic':time.monotonic(),'watcher_exited':True})
        self.hard_stop_members()

    def cancel(self):
        need(not self.populated() and not self.scope_ids() and not self.docker_ids(),
             'Cancellation requires the deployment to be withdrawn and its dedicated slice empty')
        if self.active():
            (self.run/'cancel').touch()
            for _ in range(60):
                if (self.run/'released.json').is_file() and not self.active():
                    return
                time.sleep(.1)
            raise RuntimeError('Cancellation not confirmed')
        self.original()
        persist(self.run/'released.json',{'restored':self.limits(),'cancelled':True})

    def release(self):
        self.ready()
        with self.policy_lock():
            members=self.docker_ids()
            need(self.scope_ids()==set(members) and {s for s,_,_,_ in members.values()}==self.allowed
                 and len(members)==len(self.allowed) and all(state=='running' and health in ('healthy','-')
                 for _,state,_,health in members.values()),'Healthy production members required')
            self.ensure_no_restart(members)
            (self.run/'releasing').touch()
            try:
                self.restore_policies(self.docker_ids())
                self.ready(protected=False)
                persist(self.run/'release',{'members':sorted(members),'monotonic':time.monotonic()})
            except BaseException:
                (self.run/'releasing').unlink(missing_ok=True)
                raise
        for _ in range(50):
            if (self.run/'released.json').is_file() and not self.active():
                need(self.limits()==self.read('original.json')['limits'],'Original limits differ')
                return
            time.sleep(.1)
        (self.run/'releasing').unlink(missing_ok=True)
        raise RuntimeError('Guard release not confirmed; inspect state')

    def request_budget(self,percent):
        self.ready()
        state=self.read('state.json')
        need(state.get('budget_api')==1,'The running watcher does not support live budget changes')
        members=self.docker_ids()
        scopes=self.scope_ids()
        need(scopes<=set(members) and all(members[c][2]=='no' for c in scopes)
             and len({m[0] for m in members.values()})==len(members),'Cannot verify startup membership')
        now=time.monotonic()
        reason=budget_rejection(state['budget'],percent,state['ceiling'],state['stable_since'],state['last_change'],now)
        need(reason is None,reason or '')
        token=time.monotonic_ns()
        persist(self.run/'budget-request.json',{'id':token,'monotonic':now,'members':sorted(scopes),'budget':percent})
        for _ in range(40):
            if (self.run/'budget-result.json').exists():
                result=self.read('budget-result.json')
                if result['id']==token:
                    need(result['accepted'],result['reason'] or 'Budget rejected')
                    return
            time.sleep(.1)
        raise RuntimeError('Startup budget change not acknowledged')


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--simulation',action='store_true')
    parser.add_argument('--budget',type=int)
    parser.add_argument('action',choices=('arm','rearm','recover-boot','watch','ready','status','resume','release',
                                         'cancel','failsafe','stop-members','protect','budget','handoff','standby','standby-end'))
    args=parser.parse_args()
    os.umask(0o077)
    need(os.geteuid()==0 and socket.gethostname().split('.')[0]=='srv2210725','Unexpected host')
    guard=Guard(args.simulation)
    if args.action=='status':
        print(json.dumps(guard.read('state.json')))
    elif args.action=='resume':
        state=guard.read('state.json')
        since=state.get('cool_since')
        need(state['budget']>1,'Minimum startup quota reached; keep the stack fenced until the load is reconciled')
        need(guard.active() and state['mode']=='stopped' and since is not None and time.monotonic()-since>=60,
             'Stopped workloads require sixty continuous seconds below forty percent')
        need(not guard.populated() and all(s in ('exited','dead') for _,s,_,_ in guard.docker_ids().values()),
             'Withdraw unfinished Portainer creations and reconcile stopped services before readmission')
        (guard.run/'resume').touch()
    elif args.action=='budget':
        guard.request_budget(args.budget)
    elif args.action=='stop-members':
        guard.hard_stop_members()
    else:
        getattr(guard,args.action.replace('-','_'))()


if __name__=='__main__':
    try:
        main()
    except Exception as error:
        print(str(error) if type(error) is RuntimeError else 'Startup guard failed: '+type(error).__name__,file=sys.stderr)
        sys.exit(1)
