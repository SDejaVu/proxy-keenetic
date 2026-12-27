#!/usr/bin/env python3
"""Упаковка релиза proxy-keenetic.

Ожидает готовые бинарники dist/proxy-mipsle и dist/proxy-redirect-mipsle.
Создаёт:
  dist/proxy-keenetic-<version>.tar.gz  (раскладывается в /opt)
  dist/SHA256SUMS
"""
import hashlib
import io
import os
import sys
import tarfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST = os.path.join(ROOT, 'dist')
version = sys.argv[1] if len(sys.argv) > 1 else '1.2.0'
tar_name = 'proxy-keenetic-%s.tar.gz' % version
tar_path = os.path.join(DIST, tar_name)

entries = [
    # repository source -> archive path (relative to /opt), mode
    ('dist/proxy-mipsle', 'sbin/proxy', 0o755),
    ('dist/proxy-redirect-mipsle', 'sbin/proxy-redirect', 0o755),
    ('deploy/S91proxy', 'etc/init.d/S91proxy', 0o755),
    ('deploy/S92redirect', 'etc/init.d/S92redirect', 0o755),
    ('deploy/firewall.sh', 'etc/proxy/firewall.sh', 0o755),
    ('deploy/run-proxy.sh', 'etc/proxy/run-proxy.sh', 0o755),
    ('deploy/run-redirect.sh', 'etc/proxy/run-redirect.sh', 0o755),
    ('deploy/exclude-devices.txt.example', 'etc/proxy/exclude-devices.txt.example', 0o644),
    ('deploy/client.json.none.example', 'etc/proxy/client.json.none.example', 0o644),
    ('deploy/client.json.password.example', 'etc/proxy/client.json.password.example', 0o644),
    ('deploy/client.json.cert.example', 'etc/proxy/client.json.cert.example', 0o644),
    ('deploy/90-proxy.sh', 'etc/ndm/netfilter.d/90-proxy.sh', 0o755),
    ('deploy/proxy-watchdog', 'etc/cron.1min/proxy-watchdog', 0o755),
]

for rel, _, _ in entries:
    p = os.path.join(ROOT, rel)
    if not os.path.isfile(p):
        sys.exit('missing file: ' + rel)

with tarfile.open(tar_path, 'w:gz') as tf:
    for rel, arc, mode in entries:
        src = os.path.join(ROOT, rel)
        data = open(src, 'rb').read()
        ti = tarfile.TarInfo(arc)
        ti.size = len(data)
        ti.mode = mode
        ti.mtime = 1798329600  # фиксированное время для воспроизводимости
        ti.uid = ti.gid = 0
        ti.uname = ti.gname = 'root'
        tf.addfile(ti, io.BytesIO(data))


def sha256(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


sums = []
for name in ('proxy-mipsle', 'proxy-redirect-mipsle', tar_name):
    sums.append('%s  %s' % (sha256(os.path.join(DIST, name)), name))
with open(os.path.join(DIST, 'SHA256SUMS'), 'w', encoding='ascii', newline='\n') as f:
    f.write('\n'.join(sums) + '\n')
print('\n'.join(sums))
