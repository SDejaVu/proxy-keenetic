#!/usr/bin/env python3
"""Обновление встроенного GeoIP-списка российских сетей (ru.zone).

Источник: https://www.ipdeny.com/ipblocks/data/aggregated/ru-aggregated.zone
Файл ru.zone уже лежит в репозитории; запускать при необходимости обновить GeoIP:
    python update_ru_zone.py
После обновления пересоберите proxy-redirect (ru.zone встраивается через go:embed).
"""
import ipaddress
import os
import ssl
import urllib.request

URL = 'https://www.ipdeny.com/ipblocks/data/aggregated/ru-aggregated.zone'
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'ru.zone')

ctx = ssl._create_unverified_context()
data = urllib.request.urlopen(URL, timeout=40, context=ctx).read().decode()
lines = [l.strip() for l in data.splitlines() if l.strip()]
for line in lines:
    ipaddress.ip_network(line)  # проверка формата
with open(OUT, 'w', encoding='ascii', newline='\n') as f:
    f.write('\n'.join(lines) + '\n')
print('written %s: %d CIDR' % (OUT, len(lines)))
