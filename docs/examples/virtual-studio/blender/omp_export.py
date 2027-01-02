# Rendert aus einem Blender-Set je Kamera die Bilder für den Node „Virtual Studio“ (Hintergrund, Vordergrund, Werte).
#
#   blender -b set.blend -P omp_export.py -- --out data/media/studio --name news [--size 1920x1080] [--samples 64]
#
# Vereinbarungen im Set (s. BENUTZERHANDBUCH „Virtuelles Studio“):
#   * Sammlung „Vordergrund“ (oder „Foreground“): was vor der Person steht (Tisch, Pult).
#   * Objekte, deren Name mit „Monitor“ beginnt: werden als grüne Fläche ausgegeben (höchstens zwei werden vom Node genutzt).
#   * Ein Leerobjekt „Person“ am Standort der Füße: daraus folgt die Bodenlinie.
#
# Gerendert wird mit Cycles auf der CPU (braucht keine Grafikkarte). Das Set selbst wird nicht gespeichert.
import argparse
import json
import os
import sys
import tempfile

import bpy
import numpy as np
from bpy_extras.object_utils import world_to_camera_view

MARGIN = 0.2  # wie „scene.margin“ des Nodes: Rand für Schwenk und Zoom
FOREGROUND = ("vordergrund", "foreground")
GREEN = (0.0, 212 / 255, 10 / 255)


def arguments():
    p = argparse.ArgumentParser(prog="omp_export.py")
    p.add_argument("--out", required=True)
    p.add_argument("--name", required=True, help="Name des Sets, Anfang der Dateinamen")
    p.add_argument("--size", default="1920x1080", help="Format der Kamera am Studio-Node")
    p.add_argument("--samples", type=int, default=64)
    p.add_argument("--camera", action="append", help="nur diese Kamera(s); sonst alle")
    p.add_argument("--threads", type=int, default=max(1, (os.cpu_count() or 2) // 2))
    return p.parse_args(sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else [])


def slug(text):
    return "".join(c if c.isalnum() else "-" for c in text.lower()).strip("-")


def foreground_objects(scene):
    found = set()
    for coll in scene.collection.children_recursive:
        if coll.name.lower().startswith(FOREGROUND):
            found.update(coll.all_objects)
    return found


def set_margin(scene, camera, width, height):
    """Mehr Bild rundherum bei unverändertem Ausschnitt in der Mitte."""
    data = camera.data
    scene.render.resolution_x = round(width * (1 + MARGIN))
    scene.render.resolution_y = round(height * (1 + MARGIN))
    scene.render.resolution_percentage = 100
    vertical = data.sensor_fit == "VERTICAL" or (data.sensor_fit == "AUTO" and height > width)
    if data.type == "ORTHO":
        data.ortho_scale *= 1 + MARGIN
    elif vertical:
        if data.sensor_fit == "AUTO":
            data.sensor_width *= 1 + MARGIN  # bei AUTO gilt sensor_width für die längere Seite
        else:
            data.sensor_height *= 1 + MARGIN
    else:
        data.sensor_width *= 1 + MARGIN
    data.shift_x /= 1 + MARGIN
    data.shift_y /= 1 + MARGIN


def mask_output(scene, folder):
    """Compositor: Maske aller Monitore (Objektindex 1) als eigene Datei, verdeckte Teile fehlen darin."""
    scene.view_layers[0].use_pass_object_index = True
    scene.use_nodes = True
    tree = scene.node_tree
    tree.nodes.clear()
    layers = tree.nodes.new("CompositorNodeRLayers")
    composite = tree.nodes.new("CompositorNodeComposite")
    composite.use_alpha = True
    tree.links.new(layers.outputs["Image"], composite.inputs["Image"])
    tree.links.new(layers.outputs["Alpha"], composite.inputs["Alpha"])
    ident = tree.nodes.new("CompositorNodeIDMask")
    ident.index = 1
    ident.use_antialiasing = True
    out = tree.nodes.new("CompositorNodeOutputFile")
    out.base_path = folder
    out.format.file_format = "PNG"
    out.format.color_mode = "BW"
    out.file_slots[0].path = "mask"
    tree.links.new(layers.outputs["IndexOB"], ident.inputs["ID value"])
    tree.links.new(ident.outputs["Alpha"], out.inputs[0])


def pixels(path):
    image = bpy.data.images.load(path, check_existing=False)
    data = np.empty(len(image.pixels), dtype=np.float32)
    image.pixels.foreach_get(data)
    return image, data.reshape(-1, 4)


def paint_green(path, mask_path):
    image, data = pixels(path)
    mask_image, mask = pixels(mask_path)
    inside = mask[:, 0] > 0.4  # die Farbdarstellung des Sets dämpft Weiß, deshalb nicht 0,5+
    data[inside, :3] = GREEN
    image.pixels.foreach_set(data.ravel())
    image.filepath_raw = path
    image.file_format = "PNG"
    image.save()
    bpy.data.images.remove(image)
    bpy.data.images.remove(mask_image)
    return int(inside.sum())


def render(scene, path):
    scene.render.filepath = path
    bpy.ops.render.render(write_still=True)


def main():
    args = arguments()
    width, height = (int(v) for v in args.size.lower().split("x"))
    out = os.path.abspath(args.out)
    os.makedirs(out, exist_ok=True)
    scene = bpy.context.scene
    cameras = [o for o in scene.objects if o.type == "CAMERA" and (not args.camera or o.name in args.camera)]
    if not cameras:
        raise SystemExit("omp_export: keine passende Kamera im Set")

    front = foreground_objects(scene)
    monitors = [o for o in scene.objects if o.name.lower().startswith("monitor") and o.type != "EMPTY"]
    person = next((o for o in scene.objects if o.name.lower().startswith("person")), None)
    drawable = [o for o in scene.objects if o.type not in ("CAMERA", "LIGHT", "EMPTY")]
    wanted = {o: o.visible_camera for o in drawable}
    for o in scene.objects:
        o.pass_index = 1 if o in monitors else 0

    scene.render.engine = "CYCLES"
    scene.cycles.device = "CPU"
    scene.cycles.samples = args.samples
    try:
        scene.cycles.denoiser = "OPENIMAGEDENOISE"
        scene.cycles.use_denoising = True
    except TypeError:  # Blender ohne Rauschfilter: dann mehr --samples wählen
        scene.cycles.use_denoising = False
    scene.render.threads_mode = "FIXED"
    scene.render.threads = args.threads
    scene.render.image_settings.file_format = "PNG"
    scene.render.image_settings.color_mode = "RGBA"

    with tempfile.TemporaryDirectory() as tmp:
        for camera in cameras:
            scene.camera = camera
            lens = (camera.data.sensor_width, camera.data.sensor_height, camera.data.shift_x, camera.data.shift_y, camera.data.ortho_scale)
            set_margin(scene, camera, width, height)
            base = f"{args.name}-{slug(camera.name)}"
            info = {"scene.margin": MARGIN * 100, "background.image": f"{base}-hintergrund.png", "front.image": ""}

            # Hintergrund: Vordergrund unsichtbar für die Kamera, er wirft aber weiter Schatten.
            for o in drawable:
                o.visible_camera = wanted[o] and o not in front
            scene.render.film_transparent = False
            mask_output(scene, tmp)
            path = os.path.join(out, info["background.image"])
            render(scene, path)
            if monitors:
                painted = paint_green(path, os.path.join(tmp, f"mask{scene.frame_current:04d}.png"))
                info["screen1.color"] = "green" if painted else "off"
                if not painted:
                    print(f"omp_export: {camera.name}: kein Monitor im Bild")

            if front:
                for o in drawable:
                    o.visible_camera = wanted[o] and o in front
                scene.render.film_transparent = True
                scene.use_nodes = False
                info["front.image"] = f"{base}-vordergrund.png"
                render(scene, os.path.join(out, info["front.image"]))

            if person:
                bpy.context.view_layer.update()
                y = world_to_camera_view(scene, camera, person.matrix_world.translation).y
                info["background.floor"] = round(min(100.0, max(10.0, (1 - y) * 100)))
            # Der Node nennt Bilder relativ zum Medienordner (…/media); Bilder in dessen Unterordner „studio“ heißen dort „studio/…“.
            if os.path.basename(out) == "studio":
                for key in ("background.image", "front.image"):
                    if info[key]:
                        info[key] = "studio/" + info[key]
            with open(os.path.join(out, f"{base}.json"), "w", encoding="utf-8") as f:
                json.dump(info, f, indent=2)
            print(f"omp_export: {camera.name}: {info}")
            camera.data.sensor_width, camera.data.sensor_height, camera.data.shift_x, camera.data.shift_y, camera.data.ortho_scale = lens


main()
