#!/usr/bin/env python3
"""Künstlicher Splat-Raum zum Ausprobieren von `splatset` ohne eigene Aufnahme: python3 splat-demo.py demo.ply
Achsen wie bei üblichen Aufnahmen: y nach unten, z nach vorn. Boden bei y = 1,2, Person etwa bei z = 4."""
import math, random, struct, sys

random.seed(7)
points = []


def plane(o, a, b, color, step, noise=0.03, checker=0.0):
    na, nb = int(math.dist((0, 0, 0), a) / step), int(math.dist((0, 0, 0), b) / step)
    for i in range(na):
        for j in range(nb):
            s, t = (i + random.random()) / na, (j + random.random()) / nb
            shade = 1 + random.uniform(-noise, noise) - checker * ((int(s * na * step * 2) + int(t * nb * step * 2)) % 2)
            points.append(([o[k] + a[k] * s + b[k] * t for k in range(3)], step * 0.8, [c * shade for c in color]))


plane((-5, 1.2, 1), (10, 0, 0), (0, 0, 7), (0.35, 0.24, 0.17), 0.035, checker=0.25)   # Boden
plane((-5, -2.8, 8), (10, 0, 0), (0, 4, 0), (0.16, 0.24, 0.40), 0.035)                # Rückwand
plane((-5, -2.8, 1), (0, 0, 7), (0, 4, 0), (0.30, 0.20, 0.28), 0.04)                  # linke Wand
plane((5, -2.8, 1), (0, 0, 7), (0, 4, 0), (0.30, 0.20, 0.28), 0.04)                   # rechte Wand
plane((-2.6, -1.55, 7.93), (2.4, 0, 0), (0, 1.35, 0), (0.03, 0.03, 0.04), 0.02)       # Monitorrahmen
plane((-2.5, -1.45, 7.9), (2.2, 0, 0), (0, 1.15, 0), (0.0, 0.83, 0.04), 0.018, 0.0)   # grüne Fläche
for x in (1.2, 1.9, 2.6, 3.3):                                                        # Leuchtstreifen
    plane((x, -2.4, 7.9), (0.12, 0, 0), (0, 3.2, 0), (0.75, 0.85, 1.0), 0.02)
plane((-1.3, 0.45, 3.2), (2.6, 0, 0), (0, 0, 0.6), (0.75, 0.76, 0.78), 0.012)         # Tischplatte
plane((-1.15, 0.45, 3.2), (2.3, 0, 0), (0, 0.75, 0), (0.12, 0.14, 0.22), 0.012)       # Tischfront
plane((-1.15, 0.62, 3.19), (2.3, 0, 0), (0, 0.07, 0), (0.75, 0.10, 0.16), 0.01)       # roter Streifen

fields = "x y z f_dc_0 f_dc_1 f_dc_2 opacity scale_0 scale_1 scale_2 rot_0 rot_1 rot_2 rot_3".split()
with open(sys.argv[1], "wb") as f:
    head = f"ply\nformat binary_little_endian 1.0\nelement vertex {len(points)}\n" + "".join(f"property float {n}\n" for n in fields) + "end_header\n"
    f.write(head.encode())
    for p, size, color in points:
        s = math.log(size)
        f.write(struct.pack("<14f", *p, *((c - 0.5) / 0.28209479 for c in color), 3.0, s, s, s, 1, 0, 0, 0))
print(len(points), "Splats")
