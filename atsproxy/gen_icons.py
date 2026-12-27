#!/usr/bin/env python3
"""Генерация встроенных в atsproxy иконок Kproxy.

Требования: Python 3.9+, Pillow, numpy.
Иконки уже лежат в репозитории; скрипт нужен для их пересоздания:
    python gen_icons.py
"""
import os
import numpy as np
from PIL import Image, ImageDraw, ImageFilter

out = os.path.dirname(os.path.abspath(__file__))
os.makedirs(out, exist_ok=True)
svg = '''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#2563EB"/><stop offset="0.55" stop-color="#4F46E5"/><stop offset="1" stop-color="#7C3AED"/></linearGradient>
    <radialGradient id="glow" cx="0.25" cy="0.18" r="0.7"><stop offset="0" stop-color="#FFFFFF" stop-opacity="0.36"/><stop offset="1" stop-color="#FFFFFF" stop-opacity="0"/></radialGradient>
  </defs>
  <rect width="128" height="128" rx="30" fill="url(#bg)"/><rect width="128" height="128" rx="30" fill="url(#glow)"/>
  <rect x="2" y="2" width="124" height="124" rx="28.5" fill="none" stroke="#FFFFFF" stroke-opacity="0.18" stroke-width="2"/>
  <g fill="none" stroke="#FFFFFF" stroke-width="15" stroke-linecap="round" stroke-linejoin="round"><path d="M44 33V95"/><path d="M44 64L82 33"/><path d="M56 55L86 95"/></g>
  <circle cx="99" cy="29" r="14.5" fill="#FFFFFF"/><circle cx="99" cy="29" r="10.5" fill="#22C55E"/>
</svg>
'''
open(os.path.join(out, 'favicon.svg'), 'w', encoding='ascii', newline='\n').write(svg)
S = 512
y, x = np.mgrid[0:S, 0:S].astype(np.float32)
t = (x + y) / (2 * (S - 1))
c0 = np.array([37, 99, 235], dtype=np.float32)
c1 = np.array([79, 70, 229], dtype=np.float32)
c2 = np.array([124, 58, 237], dtype=np.float32)
t1 = np.clip(t / 0.55, 0, 1)[..., None]
t2 = np.clip((t - 0.55) / 0.45, 0, 1)[..., None]
rgb = np.where((t < 0.55)[..., None], c0 * (1 - t1) + c1 * t1, c1 * (1 - t2) + c2 * t2)
img = Image.fromarray(rgb.astype(np.uint8), 'RGB').convert('RGBA')
glow = Image.new('RGBA', (S, S), (0, 0, 0, 0))
ImageDraw.Draw(glow).ellipse([-110, -170, 290, 230], fill=(255, 255, 255, 70))
glow = glow.filter(ImageFilter.GaussianBlur(70))
img = Image.alpha_composite(img, glow)
d = ImageDraw.Draw(img, 'RGBA')
d.rounded_rectangle([6, 6, S - 7, S - 7], radius=114, outline=(255, 255, 255, 48), width=6)
white = (255, 255, 255, 255)
k = 4.0
w = int(15 * k)


def seg(x1, y1, x2, y2):
    d.line([x1 * k, y1 * k, x2 * k, y2 * k], fill=white, width=w)
    r = w / 2
    for px, py in ((x1 * k, y1 * k), (x2 * k, y2 * k)):
        d.ellipse([px - r, py - r, px + r, py + r], fill=white)


seg(44, 33, 44, 95)
seg(44, 64, 82, 33)
seg(56, 55, 86, 95)
cx, cy = 99 * k, 29 * k
d.ellipse([cx - 49, cy - 49, cx + 49, cy + 49], fill=white)
d.ellipse([cx - 35, cy - 35, cx + 35, cy + 35], fill=(34, 197, 94, 255))
mask = Image.new('L', (S, S), 0)
ImageDraw.Draw(mask).rounded_rectangle([0, 0, S - 1, S - 1], radius=120, fill=255)
img.putalpha(mask)
for size, name in [(32, 'favicon-32.png'), (64, 'favicon-64.png'), (180, 'apple-touch-icon.png'), (256, 'favicon-256.png')]:
    img.resize((size, size), Image.LANCZOS).save(os.path.join(out, name), 'PNG', optimize=True)
img.resize((256, 256), Image.LANCZOS).save(os.path.join(out, 'favicon.ico'), format='ICO', sizes=[(16, 16), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
print('icons written:', sorted(os.listdir(out)))
