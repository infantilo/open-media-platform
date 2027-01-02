# Baut ein kleines Beispielset (zwei Kameras, ein Monitor, ein Tisch) und speichert es als .blend:
#
#   blender -b -P demo_set.py -- demo.blend
import math
import sys

import bpy
from mathutils import Vector

bpy.ops.wm.read_factory_settings(use_empty=True)
scene = bpy.context.scene


def material(name, color, rough=0.6, glow=0.0):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = (*color, 1)
    b.inputs["Roughness"].default_value = rough
    if glow:
        b.inputs["Emission"].default_value = (*color, 1)
        b.inputs["Emission Strength"].default_value = glow
    return m


def link(obj, collection=None):
    (collection or scene.collection).objects.link(obj)
    return obj


def box(name, location, size, mat, collection=None, bevel=0.02):
    x, y, z = (s / 2 for s in size)
    v = [(-x, -y, -z), (x, -y, -z), (x, y, -z), (-x, y, -z), (-x, -y, z), (x, -y, z), (x, y, z), (-x, y, z)]
    f = [(0, 3, 2, 1), (4, 5, 6, 7), (0, 1, 5, 4), (1, 2, 6, 5), (2, 3, 7, 6), (3, 0, 4, 7)]
    mesh = bpy.data.meshes.new(name)
    mesh.from_pydata(v, [], f)
    mesh.materials.append(mat)
    obj = link(bpy.data.objects.new(name, mesh), collection)
    obj.location = location
    if bevel:
        mod = obj.modifiers.new("Kante", "BEVEL")
        mod.width, mod.segments = bevel, 2
    return obj


floor = material("Boden", (0.03, 0.04, 0.07), 0.25)
wall = material("Wand", (0.02, 0.07, 0.18))
panel = material("Lamelle", (0.05, 0.14, 0.32), 0.4)
red = material("Band", (0.6, 0.02, 0.02), glow=1.5)
blue = material("Licht", (0.15, 0.5, 1.0), glow=3.0)
white = material("Platte", (0.75, 0.77, 0.8), 0.3)
dark = material("Rahmen", (0.005, 0.006, 0.008), 0.3)

box("Boden", (0, 0, -0.05), (14, 12, 0.1), floor, bevel=0)
box("Wand", (0, 3.6, 2.5), (14, 0.2, 5), wall, bevel=0)
for i in range(-9, 10):
    box(f"Lamelle{i}", (i * 0.65, 3.42, 2.0), (0.14, 0.16, 4.0), panel)
box("Band", (0, 3.38, 0.75), (12, 0.06, 0.1), red, bevel=0)
box("Lichtleiste", (0, 3.38, 0.35), (12, 0.06, 0.03), blue, bevel=0)
box("Rahmen", (-1.35, 3.28, 2.05), (2.5, 0.08, 1.46), dark)
box("Monitor1", (-1.35, 3.22, 2.05), (2.35, 0.02, 1.32), material("Bild", (0.0, 0.2, 0.0)), bevel=0)
for x in (-3.6, 3.6):
    box(f"Saeule{x}", (x, 2.6, 1.9), (0.18, 0.18, 3.8), blue)

front = bpy.data.collections.new("Vordergrund")
scene.collection.children.link(front)
box("Tischfuss", (0, -0.15, 0.38), (1.5, 0.45, 0.76), wall, front, 0.05)
box("Tischplatte", (0, -0.17, 0.79), (1.9, 0.7, 0.06), white, front)
box("Tischband", (0, -0.385, 0.6), (1.5, 0.02, 0.05), red, front, 0)

person = link(bpy.data.objects.new("Person", None))
person.location = (0, 0.45, 0)

for name, energy, size, location, color in [("Haupt", 120, 2.5, (-2.5, -2.5, 3.5), (1, 0.97, 0.92)), ("Aufhell", 45, 3, (3, -2, 2.5), (0.8, 0.88, 1)), ("Decke", 90, 5, (0, 1.5, 4.2), (0.7, 0.8, 1))]:
    light = bpy.data.lights.new(name, "AREA")
    light.energy, light.size, light.color = energy, size, color
    obj = link(bpy.data.objects.new(name, light))
    obj.location = location
    obj.rotation_euler = (Vector((0, 1, 1)) - obj.location).to_track_quat("-Z", "Y").to_euler()

world = bpy.data.worlds.new("Welt")
world.use_nodes = True
world.node_tree.nodes["Background"].inputs["Color"].default_value = (0.01, 0.015, 0.03, 1)
scene.world = world

# Zwei Kameras auf dieselbe Bühne: gerade von vorn und schräg von rechts.
for name, angle in [("Kamera1", 0), ("Kamera2", 28)]:
    cam = bpy.data.cameras.new(name)
    cam.lens = 38
    obj = link(bpy.data.objects.new(name, cam))
    distance, a = 4.2, math.radians(angle)
    obj.location = (math.sin(a) * distance, 0.45 - math.cos(a) * distance, 1.45)
    obj.rotation_euler = (Vector((0, 0.45, 1.25)) - obj.location).to_track_quat("-Z", "Y").to_euler()
scene.camera = scene.objects["Kamera1"]

path = sys.argv[sys.argv.index("--") + 1]
bpy.ops.wm.save_as_mainfile(filepath=bpy.path.abspath("//") + path if not path.startswith("/") else path)
