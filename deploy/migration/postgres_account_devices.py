"""Compare account and linked-device evidence over pinned SSH. Print only counts."""
import argparse
import json
import os
from pathlib import Path
import re
import shlex
import subprocess as sp
import sys
import time


def evidence(pg, fingerprint):
    if not re.fullmatch(r'[a-f0-9]{64}',fingerprint):
        raise ValueError('Invalid private user fingerprint')
    # The source postmaster processes only the 18-user/5-device relations. No
    # hash, account UUID, WhatsApp address or phone is returned in cleartext.
    rows=pg.query("""
    BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
    SET LOCAL statement_timeout='2s';
    SELECT json_build_array('users',count(*),count(*) FILTER (WHERE is_active)) FROM public.users;
    SELECT json_build_array('user',u.is_active,a.is_active,coalesce(u.password_hash,'')<>'',
          encode(sha256(convert_to(jsonb_build_array(u.id,u.account_id,u.password_hash,u.is_admin)::text,'UTF8')),'hex'))
    FROM public.users u JOIN public.accounts a ON a.id=u.account_id
    WHERE encode(sha256(convert_to(u.username,'UTF8')),'hex')='"""+fingerprint+"""';
    SELECT json_build_array('device',
          encode(sha256(convert_to(jsonb_build_array(d.id,d.account_id,d.jid)::text,'UTF8')),'hex'),
          CASE WHEN d.status IN ('connected','disconnected','connecting','pending','error','qr','qr_pending')
               THEN d.status ELSE 'other' END,
          EXISTS(SELECT FROM public.whatsmeow_device m WHERE m.jid::text=d.jid::text))
    FROM public.devices d;
    ROLLBACK;""")
    return [json.loads(row) for row in rows.splitlines()]


def combine(old,new):
    from collections import Counter
    def by(records,label):
        return [r[1:] for r in records if r[0]==label]
    old_users=by(old,'users')[0]
    new_users=by(new,'users')[0]
    a,b=by(old,'user'),by(new,'user')
    def devices(records):
        return {key:(status,paired) for key,status,paired in by(records,'device')}
    x,y=devices(old),devices(new)
    online={key for key,(status,_) in x.items() if status=='connected'}
    old_paired={key for key,(_,paired) in x.items() if paired}
    new_paired={key for key,(_,paired) in y.items() if paired}
    return {'source_users':old_users[0],'destination_users':new_users[0],'destination_active_users':new_users[1],
            'user_match_unique':len(a)==len(b)==1,
            'selected_user_active':len(b)==1 and b[0][0] and b[0][1],
            'selected_user_credential_account_and_role_unchanged':len(a)==len(b)==1 and b[0][2] and a==b,
            'source_devices':len(x),'destination_devices':len(y),'device_identities_unchanged':set(x)==set(y),
            'source_states':dict(Counter(v[0] for v in x.values())),'destination_states':dict(Counter(v[0] for v in y.values())),
            'source_exact_pairings':len(old_paired),'destination_exact_pairings':len(new_paired),
            'exact_pairings_unchanged':old_paired==new_paired,
            'source_connected_still_paired':len(online & new_paired),
            'source_connected_still_connected':sum(key in y and y[key][0]=='connected' for key in online)}


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('action',choices=('source','target','relay'))
    parser.add_argument('tag')
    args=parser.parse_args()
    if not re.fullmatch(r'final[a-z0-9]{1,19}',args.tag):
        raise ValueError('Invalid final tag')
    if args.action=='relay':
        def cmd(host,base,action):
            entry=['python3',base+'/cpu_guard.py','--state-dir','/run/clarin-validation-migrate-01','run','--',
                   'python3',base+'/postgres_account_devices.py',action,args.tag]
            return ['ssh','-T','-o','BatchMode=yes','-o','StrictHostKeyChecking=yes','-o','HostKeyAlgorithms=ssh-ed25519',
                    '-o','UpdateHostKeys=no',host,shlex.join(entry)]
        orig=cmd('vps','/root/clarin-migrate-20261130','source')
        dest=cmd('vps_kvm2','/root/deploy/clarin/migrate-20261130','target')
        fingerprint=sys.stdin.buffer.readline(100).strip()
        payload=sp.run(orig,input=fingerprint,stdout=sp.PIPE,check=True).stdout
        if len(payload)>8192: raise ValueError('Unexpected number of device records')
        sp.run(dest,input=payload,check=True)
        return
    import postgres_rehearsal as g
    os.umask(0o077)
    g.require_task()
    if args.action=='source':
        g.require(g.HOST==g.ORIGIN and not sys.stdout.isatty(),'Private source pipe required')
        fingerprint=sys.stdin.read(100).strip()
        rows=evidence(g.PG(g.SOURCE_PG,'clarin_final_account_check'),fingerprint)
        print(json.dumps([fingerprint,rows]))
    else:
        g.require(g.HOST==g.DESTINATION and not sys.stdin.isatty(),'Private target pipe required')
        fingerprint,old=json.loads(sys.stdin.buffer.read(8193))
        ready=g.BASES[g.HOST]/'postgres'/args.tag
        r=json.loads((ready/'restore.json').read_text())
        owners=g.docker('ps','--filter','volume='+r['volume'],'--format','{{.Names}}').splitlines()
        g.require(r['verified'] and r['final_candidate'] and owners==[g.NEW_PG],'Unexpected live PostgreSQL volume')
        pg=g.PG(g.NEW_PG,'clarin_final_account_check')
        report=combine(old,evidence(pg,fingerprint))
        started=g.docker('inspect','-f','{{.State.StartedAt}}','clarin-validation-backend')
        g.require(re.fullmatch(r'[0-9T:.\-]+Z',started),'Unexpected backend start timestamp')
        report['connected_pairings_refreshed_since_current_backend_start']=int(pg.query(
            "BEGIN READ ONLY; SET LOCAL statement_timeout='2s'; SELECT count(*) FROM public.devices d "
            "WHERE status='connected' AND last_seen_at>='"+started+"'::timestamptz "
            "AND EXISTS(SELECT FROM public.whatsmeow_device m WHERE m.jid::text=d.jid::text); ROLLBACK;"))
        g.save(ready/('user-devices-live-'+str(time.time_ns())+'.json'),report)
        print(json.dumps(report))


if __name__=='__main__':
    try:
        main()
    except Exception as error:
        print('Account/device verification failed: '+type(error).__name__,file=sys.stderr)
        sys.exit(1)
