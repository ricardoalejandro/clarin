"""Serve a 503 for the canonical site and media hosts during a controlled cutover."""
import argparse
import ipaddress
import json
import socket
import subprocess


NAME = 'clarin-migration-maintenance'
OWNER = 'com.clarin.migration.maintenance'
PAGE = """const http=require('node:http');
http.createServer((req,res)=>{
  res.writeHead(503,{'Content-Type':'text/html; charset=utf-8','Retry-After':'120','Cache-Control':'no-store'});
  res.end('<!doctype html><html lang="es"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Clarín en mantenimiento</title><h1>Clarín está en mantenimiento</h1><p>Estamos trasladando el servicio. Vuelve a intentarlo en unos minutos.</p></html>');
}).listen(8080,'0.0.0.0');"""


def docker(*args):
    return subprocess.check_output(['docker', *args], text=True, stderr=subprocess.PIPE, timeout=60).strip()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('action', choices=('enable', 'disable'))
    p.add_argument('--operator-ip', help='Public operator address for the cutover checks')
    args = p.parse_args()
    if socket.gethostname() != 'srv2210725':
        raise ValueError('Wrong host')
    if args.action == 'disable':
        meta = json.loads(docker('inspect', NAME))[0]
        if meta['Config']['Labels'].get(OWNER) != 'true':
            raise ValueError('Container ownership differs')
        docker('stop', '-t', '5', NAME)
        docker('rm', NAME)
        return
    # When supplied, only this single address can reach the normal service.
    exception = ''
    if args.operator_ip:
        addr = ipaddress.ip_address(args.operator_ip)
        if not addr.is_global:
            raise ValueError('Expected a single public operator address')
        exception = ' && !ClientIP(`' + str(addr) + '`)'
    image = docker('inspect', '-f', '{{.Image}}', 'clarin-validation-frontend')
    labels = {OWNER: 'true', 'traefik.enable': 'true', 'traefik.docker.network': 'clarin-proxy',
              'traefik.http.services.clarin-maintenance.loadbalancer.server.port': '8080'}
    for tag, host in [('app', 'clarin.naperu.cloud'), ('media', 'media.clarin.naperu.cloud'),
                      ('media-preview', 'clarin-media-preview-179-236-90-70.sslip.io')]:
        for ep in ['web', 'websecure']:
            key = 'traefik.http.routers.clarin-maintenance-' + tag + '-' + ep
            labels[key + '.rule'] = 'Host(`' + host + '`)' + exception
            labels[key + '.entrypoints'] = ep
            labels[key + '.service'] = 'clarin-maintenance'
            labels[key + '.priority'] = '2000'
            if ep == 'websecure':
                labels[key + '.tls'] = 'true'
    label_args = [item for k, v in labels.items() for item in ('--label', k + '=' + v)]
    docker('run', '-d', '--name', NAME, '--pull=never', '--network=clarin-proxy',
           '--cpus=.10', '--memory=96m', '--read-only', '--cap-drop=ALL', '--restart=unless-stopped',
           '--security-opt=no-new-privileges', '--entrypoint=node', *label_args, image, '-e', PAGE)


if __name__ == '__main__':
    main()
