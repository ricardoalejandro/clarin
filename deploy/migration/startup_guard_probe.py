"""Exercise the startup guard using an isolated sleeping container and simulated measurements."""
import json
import os
from pathlib import Path
import subprocess as sp
import sys
import time

from startup_guard import Guard, HERE, command, need


def wait_for(check,seconds):
    deadline=time.monotonic()+seconds
    while time.monotonic()<deadline:
        if check():
            return
        time.sleep(.25)
    raise RuntimeError('Simulation checkpoint timed out')


def main():
    g=Guard(True)
    name='clarin-startup-probe-v2'
    need(not command('docker','ps','-a','-q','--filter','name=^/'+name+'$'),'Probe name already in use')
    cli=[sys.executable,str(HERE),'--simulation']
    def operation(action):
        sp.run(cli+[action],check=True)
    def state():
        return g.read('state.json')
    def inject(value):
        p=g.run/'inject'
        if value is None:
            p.unlink(missing_ok=True)
        else:
            p.write_text(value)
    def check_mode(mode):
        wait_for(lambda:state()['mode']==mode,10)
    def exited():
        return command('docker','inspect','-f','{{.State.Status}} {{.RestartCount}}',cid)=='exited 0'
    def manually_resume():
        inject(None)
        wait_for(lambda:state()['cool_since'] is not None and time.monotonic()-state()['cool_since']>=60,360)
        operation('resume')
        check_mode('running')
        need(exited(),'Probe restarted without an explicit start')
        command('docker','start',cid)
    operation('arm')
    cid=''
    try:
        original=g.read('original.json')
        cid=command('docker','run','-d','--name',name,'--pull','never','--restart','unless-stopped',
                    '--label','com.docker.compose.project='+g.project,'--label','com.docker.compose.service=probe',
                    '--cgroup-parent',g.slice,'--network','none','--pids-limit','32','--memory','32m','--read-only',
                    '--entrypoint','/bin/sh','sha256:4327b9fd295502f326f44153a1045a7170ddbfffed1c3829798328556cfd09e2',
                    '-c','while :; do sleep 4; done')
        pid=command('docker','inspect','-f','{{.State.Pid}}',cid)
        need('/'+g.slice+'/docker-'+cid+'.scope' in Path('/proc',pid,'cgroup').read_text(),'Wrong probe cgroup')
        wait_for(lambda:(g.run/('protected-'+cid)).is_file(),15)
        operation('ready')
        need(g.capped(20),'Quota must persist when Docker creates a service scope')
        inject('55')
        check_mode('paused')
        wait_for(lambda:'frozen 1' in (g.group/'cgroup.events').read_text(),3)
        start=time.monotonic()
        inject(None)
        wait_for(lambda:state()['mode']=='running',360)
        pause=time.monotonic()-start
        need(pause>=60 and state()['budget']==10 and g.capped(10),'Invalid pause recovery')
        inject('60')
        check_mode('stopped')
        wait_for(exited,10)
        manually_resume()
        need(g.capped(5),'First manual re-admission must use the lower budget')
        inject('lost')
        check_mode('stopped')
        wait_for(exited,10)
        manually_resume()
        need(g.capped(2),'Second manual re-admission must use the lower budget')
        operation('release')
        need(g.limits()==original['limits'] and not g.active(),'Original quota or freezer differs after release')
        need(command('docker','inspect','-f','{{.HostConfig.RestartPolicy.Name}}',cid)=='unless-stopped',
             'Docker restart policy differs after release')
        print(json.dumps({'aggregate_quota_persisted_on_container_creation':True,'pause_seconds':round(pause,1),
              'hard_stop_and_expired_sample':True,'automatic_restarts':0,'limits_restored':True}),flush=True)
    finally:
        # This ID is the single container this invocation created; no names, projects,
        # services, images or volumes are enumerated for deletion.
        if cid and cid in g.docker_ids():
            command('docker','stop','--timeout','0',cid)
            command('docker','rm',cid)
        if not (g.run/'released.json').exists():
            operation('cancel')


if __name__=='__main__':
    os.umask(0o077)
    main()
