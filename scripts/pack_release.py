#!/usr/bin/env python3
"""Упаковка релиза atsproxy-keenetic.

Ожидает готовые бинарники dist/atsproxy-mipsle и dist/atsredirect-mipsle.
Создаёт:
  dist/atsproxy-keenetic-<version>.tar.gz  (раскладывается в /opt)
  dist/SHA256SUMS
"""
import hashlib
import os
import sys
import tarfile
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST = os.path.join(ROOT, 'dist')
version = sys.argv[1] if len(sys.argv) > 1 else '1.1.1'
tar_name = 'atsproxy-keenetic-%s.tar.gz' % version
tar_path = os.path.join(DIST, tar_name)

entries = [
    # repository source -> archive path (relative to /opt), mode
    ('dist/atsproxy-mipsle', 'sbin/atsproxy', 0o755),
    ('dist/atsredirect-mipsle', 'sbin/atsredirect', 0o755),
    ('deploy/S91atsproxy', 'etc/init.d/S91atsproxy', 0o755),
    ('deploy/S92atsredirect', 'etc/init.d/S92atsredirect', 0o755),
    ('deploy/firewall.sh', 'etc/atsproxy/firewall.sh', 0o755),
    ('deploy/run-atsproxy.sh', 'etc/atsproxy/run-atsproxy.sh', 0o755),
    ('deploy/run-atsredirect.sh', 'etc/atsproxy/run-atsredirect.sh', 0o755),
    ('deploy/exclude-devices.txt.example', 'etc/atsproxy/exclude-devices.txt.example', 0o644),
    ('deploy/client.json.none.example', 'etc/atsproxy/client.json.none.example', 0o644),
    ('deploy/client.json.password.example', 'etc/atsproxy/client.json.password.example', 0o644),
    ('deploy/client.json.cert.example', 'etc/atsproxy/client.json.cert.example', 0o644),
    ('deploy/90-atsproxy.sh', 'etc/ndm/netfilter.d/90-atsproxy.sh', 0o755),
    ('deploy/atsproxy-watchdog', 'etc/cron.1min/atsproxy-watchdog', 0o755),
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
        import io
        tf.addfile(ti, io.BytesIO(data))

def sha256(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()

sums = []
for name in ('atsproxy-mipsle', 'atsredirect-mipsle', tar_name):
    sums.append('%s  %s' % (sha256(os.path.join(DIST, name)), name))
with open(os.path.join(DIST, 'SHA256SUMS'), 'w', encoding='ascii', newline='\n') as f:
    f.write('\n'.join(sums) + '\n')
print('\n'.join(sums))
