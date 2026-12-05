"""Read-only continuity evidence for a PostgreSQL cutover. Reports contain counts only."""
import base64
from collections import Counter
import json
from pathlib import Path
import time

ALERTS=('tracked_sent_recipients_removed','tracked_sent_status_regressions',
        'tracked_sent_timestamps_changed','additional_sends_to_previously_sent_peers',
        'campaign_sent_counter_drift','missing_campaigns','completed_campaigns_reopened',
        'new_outbound_duplicates','new_webhook_duplicates')


def sql():
    return Path(__file__).with_suffix('.sql').read_text()


def read(pg):
    output=pg.query('BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n'+sql()+'\nROLLBACK;',timeout=300)
    return [json.loads(line) for line in output.splitlines()]


def compare(before, after):
    def collect(rows):
        groups={}
        for category,*values in rows:
            if category.startswith('cut_'):
                groups.setdefault(category,[]).append(values)
        if len(groups.get('cut_outbound_count',[]))!=1:
            raise ValueError('Missing continuity evidence')
        return groups

    def indexed(group,category):
        return {row[0]:row[1:] for row in group.get(category,[])}

    first,last=collect(before),collect(after)
    old_campaigns,new_campaigns=(indexed(g,'cut_campaign') for g in (first,last))
    old_recipients,new_recipients=(indexed(g,'cut_recipient') for g in (first,last))
    old_sent={rid:r for rid,r in old_recipients.items() if r[2]=='sent' or r[3] is not None}
    lost=set(old_sent)-set(new_recipients)
    kept=set(old_sent)&set(new_recipients)
    def sent_by_key(rows,position):
        return Counter(r[position] for r in rows.values() if r[2]=='sent')
    old_peers,new_peers=(sent_by_key(r,1) for r in (old_recipients,new_recipients))
    old_counts,new_counts=(sent_by_key(r,0) for r in (old_recipients,new_recipients))
    now=time.time()
    result={
        'campaigns':len(old_campaigns),'recipients':len(old_recipients),'historically_sent':len(old_sent),
        'source_running_campaigns':sum(c[0]=='running' for c in old_campaigns.values()),
        'scheduled_due_within_15_minutes':sum(c[0]=='scheduled' and (c[2] is None or c[2]<=now+900)
                                              for c in new_campaigns.values()),
        'tracked_sent_recipients_removed':len(lost),
        'tracked_sent_status_regressions':sum(old_sent[k][2]=='sent' and new_recipients[k][2]!='sent' for k in kept),
        'tracked_sent_timestamps_changed':sum(old_sent[k][3]!=new_recipients[k][3] for k in kept),
        'additional_sends_to_previously_sent_peers':sum(max(0,new_peers[k]-n) for k,n in old_peers.items()),
        'campaign_sent_counter_drift':sum(
            int((n[1] or 0)-(o[1] or 0)!=new_counts[k]-old_counts[k])
            for k,o in old_campaigns.items() if (n:=new_campaigns.get(k)) is not None),
        'missing_campaigns':len(set(old_campaigns)-set(new_campaigns)),
        'completed_campaigns_reopened':sum(
            o[0] in ('completed','cancelled') and new_campaigns[k][0] not in ('completed','cancelled')
            for k,o in old_campaigns.items() if k in new_campaigns),
        'outbound_rows_delta':last['cut_outbound_count'][0][0]-first['cut_outbound_count'][0][0],
    }
    for category in ('cut_outbound_duplicates','cut_webhook_duplicates'):
        a,b=(indexed(g,category) for g in (first,last))
        result['new_'+category[4:]]=sum(max(0,n[0]-a.get(k,[1])[0]) for k,n in b.items())
    return result


def vault_coverage(pg, environment):
    rows=json.loads(pg.query("BEGIN READ ONLY; SELECT coalesce(json_agg(json_build_array(k,n)), '[]') "
                             "FROM (SELECT master_key_id k,count(*) n FROM public.utility_vault GROUP BY 1) s; ROLLBACK;"))
    required={k for k,_ in rows}
    encoded=environment.get('UTILITIES_VAULT_MASTER_KEYS','')
    active=environment.get('UTILITIES_VAULT_ACTIVE_KEY_ID','')
    keys=json.loads(encoded) if encoded else {}
    valid=isinstance(keys,dict) and all(isinstance(k,str) and len(k.encode())<=64 and
              isinstance(v,str) and len(base64.b64decode(v,validate=True))==32 for k,v in keys.items())
    if not valid or (required or active or keys) and (active not in keys or not required.issubset(keys)):
        raise ValueError('Required vault key coverage failed')
    return {'vault_rows':sum(n for _,n in rows),'vault_required_versions':len(required),
            'vault_required_versions_covered':True,'vault_active_key_configured':bool(active and active in keys)}
