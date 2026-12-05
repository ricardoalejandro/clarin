"""ExecStartPre/ExecStopPost for the dedicated PostgreSQL cgroup at final cutover."""
import argparse
import json
import os
from pathlib import Path
import re

from postgres_rehearsal import BASES, HOST, ORIGIN, DESTINATION, SOURCE_PG, NEW_PG, CLUSTER_IMAGE, docker, require, private_dir, save


def quota_path():
    container=SOURCE_PG if HOST==ORIGIN else NEW_PG
    info=json.loads(docker('inspect',container))[0]
    require(info['Image']==CLUSTER_IMAGE and info['Name']=='/'+container and info['State']['Running'],
            'Expected dedicated PostgreSQL service')
    pid=int(info['State']['Pid'])
    entries=[l[3:] for l in Path('/proc',str(pid),'cgroup').read_text().splitlines() if l.startswith('0::/')]
    require(len(entries)==1,'Expected unified cgroup')
    path=(Path('/sys/fs/cgroup')/entries[0].lstrip('/')/'cpu.max').resolve()
    require(Path('/sys/fs/cgroup') in path.parents and path.parent.name=='docker-'+info['Id']+'.scope',
            'Unexpected PostgreSQL cgroup')
    return path


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action',choices=('apply','restore'))
    parser.add_argument('tag')
    args=parser.parse_args()
    require(os.geteuid()==0 and HOST in (ORIGIN,DESTINATION) and re.fullmatch(r'final[a-z0-9]{1,19}',args.tag),
            'Expected final tag and approved VPS')
    os.umask(0o077)
    base=private_dir(BASES[HOST]/'postgres')
    state=base/('quota-'+args.tag+'.json')
    restored=base/('quota-'+args.tag+'-restored.json')
    if args.action=='apply':
        require(not state.exists() and not restored.exists(),'Quota attempt already recorded')
        path=quota_path()
        original=path.read_text().strip()
        maximum,period=original.split()
        quota=int(period)*40//100
        if maximum!='max':
            quota=min(quota,int(maximum))
        limited=f'{quota} {period}'
        save(state,{'path':str(path),'inode':path.stat().st_ino,'original':original,'limited':limited})
        if original!=limited:
            path.write_text(limited)
        require(path.read_text().strip()==limited,'PostgreSQL CPU quota was not installed')
        return
    if not state.exists() or restored.exists():
        return
    record=json.loads(state.read_text())
    path=Path(record['path'])
    if path.exists():
        require(quota_path()==path and path.stat().st_ino==record['inode'],'PostgreSQL cgroup identity changed')
        value=path.read_text().strip()
        require(value in (record['original'],record['limited']),'PostgreSQL quota was changed by another operator')
        if value!=record['original']:
            path.write_text(record['original'])
        require(path.read_text().strip()==record['original'],'PostgreSQL CPU quota not restored')
    save(restored,{'original_restored_or_scope_removed':True,'scope_present':path.exists()})


if __name__=='__main__':
    main()
