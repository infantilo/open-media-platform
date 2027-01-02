//! glTF-2.0-Sets (`.glb`) als Quelle für Studio-Ebenen (Kap. 198.3): Standbild je Kamerastellung auf der CPU, mit 2×2
//! Abtastungen je Pixel. Materialien „unlit“ (eingebackenes Licht) erscheinen unverändert, andere bekommen eine schlichte
//! Richtungsschattierung; Lichter, Spiegelungen und Normalenkarten der Datei werden nicht ausgewertet.

use std::sync::atomic::{AtomicUsize, Ordering};

use gltf::material::AlphaMode;
use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_app::{AppSink, AppSrc};

use crate::splat::{Camera, Picture, Rendered, Split, view};

const MAX_TRIANGLES: usize = 3_000_000;
const MAX_TEXTURES: usize = 128;
const MAX_TEXTURE_EDGE: i32 = 8192;
const MAX_TEXELS: usize = 200_000_000;
const TILE: usize = 128;
/// Abtastungen je Pixel und Richtung.
const AA: usize = 2;
const NEAR: f32 = 0.05;

#[derive(Clone, Copy, Debug)]
struct Vertex {
    pos: [f32; 3],
    uv: [f32; 2],
    /// Linear, schon mit Materialfaktor und Schattierung.
    color: [f32; 3],
    glow: [f32; 3],
}

#[derive(Debug)]
struct Triangle {
    v: [Vertex; 3],
    texture: Option<usize>,
    glow_texture: Option<usize>,
    /// Durchsichtige Texel darunter bleiben weg.
    cutoff: f32,
}

#[derive(Debug)]
struct Texture {
    w: usize,
    h: usize,
    rgba: Vec<u8>,
}

#[derive(Debug)]
pub struct Mesh {
    triangles: Vec<Triangle>,
    textures: Vec<Texture>,
    /// Erste Kamera der Datei: Ort, Blickpunkt, oben, waagrechter Öffnungswinkel (bei 16:9).
    pub camera: Option<([f32; 3], [f32; 3], [f32; 3], f32)>,
}

impl Mesh {
    pub fn read_glb(bytes: &[u8]) -> Result<Mesh, String> {
        // Die Bibliothek prüft den Aufbau; ein trotzdem unstimmiger Bereich darf den Node nicht beenden.
        std::panic::catch_unwind(|| parse(bytes)).map_err(|_| "glTF-Datei ist in sich unstimmig".to_string())?
    }

    pub fn len(&self) -> usize {
        self.triangles.len()
    }

    pub fn is_empty(&self) -> bool {
        self.triangles.is_empty()
    }

    /// Mitte und Halbmesser des umschließenden Quaders.
    pub fn extent(&self) -> ([f32; 3], f32) {
        let (mut lo, mut hi) = ([f32::MAX; 3], [f32::MIN; 3]);
        for v in self.triangles.iter().flat_map(|t| &t.v) {
            for i in 0..3 {
                (lo[i], hi[i]) = (lo[i].min(v.pos[i]), hi[i].max(v.pos[i]));
            }
        }
        let mid = std::array::from_fn(|i| (lo[i] + hi[i]) * 0.5);
        (mid, (0..3).map(|i| (hi[i] - lo[i]).powi(2)).sum::<f32>().sqrt() * 0.5)
    }

    /// Wie [`crate::splat::Cloud::render`]. Der Hintergrund zeigt auch, was hinter dem Vordergrund liegt.
    pub fn render(&self, cam: &Camera, width: usize, height: usize, margin: f32, split: Split, threads: usize) -> Result<Rendered, String> {
        let even = |v: f32| (v / 2.0).round() as usize * 2;
        let (w, h) = (even(width as f32 * (1.0 + margin)), even(height as f32 * (1.0 + margin)));
        if width == 0 || height == 0 || w > 4096 || h > 4096 {
            return Err("unzulässige Bildgröße".into());
        }
        let (basis, focal) = view(cam, width)?;
        let len = dot(cam.up, cam.up).sqrt();
        if len < 1e-6 {
            return Err("„oben“ fehlt".into());
        }
        let up = cam.up.map(|v| v / len);
        let (sw, sh, focal) = (w * AA, h * AA, focal * AA as f32);
        let screen: Vec<Screen> = self.triangles.iter().flat_map(|t| project(t, cam, &basis, focal, sw, sh)).collect();
        // Höhe eines Bildpunkts über dem Boden: Punkt = Kamera + Abstand · Strahl.
        let floor = split.floor.map(|(p, min)| {
            let eye_height = dot(std::array::from_fn(|i| cam.eye[i] - p[i]), up);
            (min - eye_height, basis.map(|b| dot(b, up)))
        });
        let front_at = |x: f32, y: f32, z: f32| {
            z < split.depth
                && floor.is_none_or(|(min, b)| z * (b[0] * (x - sw as f32 * 0.5) / focal + b[1] * (y - sh as f32 * 0.5) / focal + b[2]) > min)
        };
        let scene = Scene { tris: &screen, textures: &self.textures, w: sw, h: sh, near: cam.near, far: cam.far };
        let behind = scene.rasterize(&|x, y, z| !front_at(x, y, z), threads);
        let before = (split.depth > 0.0).then(|| scene.rasterize(&front_at, threads)).filter(|f| f.cover.iter().any(|c| *c > 0.0));

        let srgb = srgb_table();
        let encode = |v: f32| srgb[(v.clamp(0.0, 1.0) * (srgb.len() - 1) as f32 + 0.5) as usize];
        let mut holes = 0usize;
        let mut rgba = Vec::with_capacity(w * h * 4);
        let mut depth = behind.depth;
        for (i, (c, a)) in behind.color.iter().zip(&behind.cover).enumerate() {
            holes += (a + before.as_ref().map_or(0.0, |f| f.cover[i]) < 0.5) as usize;
            rgba.extend_from_slice(&[encode(c[0]), encode(c[1]), encode(c[2]), 255]);
        }
        let front = before.map(|f| {
            let mut rgba = Vec::with_capacity(w * h * 4);
            for (i, (c, a)) in f.color.iter().zip(&f.cover).enumerate() {
                let n = if *a > 0.0 { 1.0 / a } else { 0.0 };
                rgba.extend_from_slice(&[encode(c[0] * n), encode(c[1] * n), encode(c[2] * n), (a * 255.0 + 0.5) as u8]);
                if f.depth[i] > 0.0 {
                    depth[i] = f.depth[i];
                }
            }
            Picture { w, h, rgba }
        });
        Ok(Rendered { back: Picture { w, h, rgba }, holes: holes as f32 / (w * h) as f32, front, depth })
    }
}

/// Dreieck im Bild: je Ecke Lage, 1/z und die durch z geteilten Größen (u, v, Farbe, Leuchten).
struct Screen<'a> {
    xy: [[f32; 2]; 3],
    attr: [[f32; 9]; 3],
    source: &'a Triangle,
}

fn project<'a>(t: &'a Triangle, cam: &Camera, basis: &[[f32; 3]; 3], focal: f32, w: usize, h: usize) -> Vec<Screen<'a>> {
    // Kameraraum (rechts, unten, vorn) und die Größen der Ecke.
    let points: [[f32; 11]; 3] = t.v.map(|v| {
        let rel = std::array::from_fn(|i| v.pos[i] - cam.eye[i]);
        let [x, y, z] = basis.map(|b| dot(b, rel));
        [x, y, z, v.uv[0], v.uv[1], v.color[0], v.color[1], v.color[2], v.glow[0], v.glow[1], v.glow[2]]
    });
    // An der Nahebene beschneiden (ein Dreieck wird höchstens zum Viereck).
    let mut poly: Vec<[f32; 11]> = Vec::with_capacity(4);
    for i in 0..3 {
        let (a, b) = (points[i], points[(i + 1) % 3]);
        if a[2] >= NEAR {
            poly.push(a);
        }
        if (a[2] >= NEAR) != (b[2] >= NEAR) {
            let s = (NEAR - a[2]) / (b[2] - a[2]);
            poly.push(std::array::from_fn(|k| a[k] + (b[k] - a[k]) * s));
        }
    }
    let map = |p: &[f32; 11]| {
        let iz = 1.0 / p[2];
        let xy = [w as f32 * 0.5 + focal * p[0] * iz, h as f32 * 0.5 + focal * p[1] * iz];
        let attr: [f32; 9] = std::array::from_fn(|k| if k == 0 { iz } else { p[k + 2] * iz });
        (xy, attr)
    };
    (1..poly.len().saturating_sub(1))
        .filter_map(|i| {
            let c = [map(&poly[0]), map(&poly[i]), map(&poly[i + 1])];
            let xy = c.map(|c| c.0);
            let outside = (0..2).any(|k| xy.iter().all(|p| p[k] < 0.0) || xy.iter().all(|p| p[k] > [w, h][k] as f32));
            (!outside).then(|| Screen { xy, attr: c.map(|c| c.1), source: t })
        })
        .collect()
}

struct Scene<'a> {
    tris: &'a [Screen<'a>],
    textures: &'a [Texture],
    w: usize,
    h: usize,
    near: f32,
    far: f32,
}

/// Je Ausgabepixel: mit der Deckung vormultiplizierte lineare Farbe, Deckung und kleinster Abstand (0 = nichts).
struct Samples {
    color: Vec<[f32; 3]>,
    cover: Vec<f32>,
    depth: Vec<f32>,
}

/// Auswahl der Abtastpunkte eines Durchgangs: Bildort und Abstand.
type Pass<'a> = dyn Fn(f32, f32, f32) -> bool + Sync + 'a;

impl Scene<'_> {
    fn rasterize(&self, pass: &Pass<'_>, threads: usize) -> Samples {
        let (tw, th) = (self.w.div_ceil(TILE), self.h.div_ceil(TILE));
        let mut bins = vec![Vec::new(); tw * th];
        for (i, t) in self.tris.iter().enumerate() {
            let range = |k: usize, n: usize| {
                let lo = t.xy.iter().map(|p| p[k]).fold(f32::MAX, f32::min);
                let hi = t.xy.iter().map(|p| p[k]).fold(f32::MIN, f32::max);
                (lo.max(0.0) as usize / TILE, (hi.max(0.0) as usize / TILE).min(n - 1))
            };
            let ((x0, x1), (y0, y1)) = (range(0, tw), range(1, th));
            for ty in y0..=y1 {
                for tx in x0..=x1 {
                    bins[ty * tw + tx].push(i as u32);
                }
            }
        }
        let next = AtomicUsize::new(0);
        let small = TILE / AA;
        let tiles: Vec<(usize, Vec<[f32; 5]>)> = std::thread::scope(|s| {
            let workers: Vec<_> = (0..threads.max(1))
                .map(|_| {
                    s.spawn(|| {
                        let mut done = Vec::new();
                        let mut z = vec![0.0f32; TILE * TILE];
                        let mut color = vec![[0.0f32; 3]; TILE * TILE];
                        loop {
                            let i = next.fetch_add(1, Ordering::Relaxed);
                            let Some(list) = bins.get(i) else { return done };
                            z.fill(0.0);
                            for &t in list {
                                self.triangle(&self.tris[t as usize], pass, (i % tw * TILE, i / tw * TILE), &mut z, &mut color);
                            }
                            // Auf die Ausgabegröße mitteln.
                            let mut out = vec![[0.0f32; 5]; small * small];
                            for y in 0..TILE {
                                for x in 0..TILE {
                                    let iz = z[y * TILE + x];
                                    if iz > 0.0 {
                                        let p = &mut out[y / AA * small + x / AA];
                                        for c in 0..3 {
                                            p[c] += color[y * TILE + x][c] / (AA * AA) as f32;
                                        }
                                        p[3] += 1.0 / (AA * AA) as f32;
                                        p[4] = p[4].max(iz);
                                    }
                                }
                            }
                            done.push((i, out));
                        }
                    })
                })
                .collect();
            workers.into_iter().flat_map(|t| t.join().expect("Rechen-Thread")).collect()
        });
        let (w, h) = (self.w / AA, self.h / AA);
        let mut out = Samples { color: vec![[0.0; 3]; w * h], cover: vec![0.0; w * h], depth: vec![0.0; w * h] };
        for (i, t) in tiles {
            let (ox, oy) = (i % tw * small, i / tw * small);
            for y in oy..(oy + small).min(h) {
                for x in ox..(ox + small).min(w) {
                    let [r, g, b, a, iz] = t[(y - oy) * small + x - ox];
                    out.color[y * w + x] = [r, g, b];
                    out.cover[y * w + x] = a;
                    out.depth[y * w + x] = if iz > 0.0 { 1.0 / iz } else { 0.0 };
                }
            }
        }
        out
    }

    /// `z` hält 1/Abstand je Abtastpunkt der Kachel (größer = näher).
    fn triangle(&self, t: &Screen<'_>, pass: &Pass<'_>, (ox, oy): (usize, usize), z: &mut [f32], color: &mut [[f32; 3]]) {
        let [a, b, c] = t.xy;
        let area = (b[0] - a[0]) * (c[1] - a[1]) - (c[0] - a[0]) * (b[1] - a[1]);
        if area.abs() < 1e-9 {
            return;
        }
        // Baryzentrisches Gewicht je Ecke als Ebene e0·x + e1·y + e2.
        let e: [[f32; 3]; 3] = std::array::from_fn(|i| {
            let (p, q) = (t.xy[(i + 1) % 3], t.xy[(i + 2) % 3]);
            [(p[1] - q[1]) / area, (q[0] - p[0]) / area, (p[0] * q[1] - q[0] * p[1]) / area]
        });
        let bound = |k: usize, o: usize, n: usize| {
            let lo = a[k].min(b[k]).min(c[k]);
            let hi = a[k].max(b[k]).max(c[k]);
            ((lo.max(0.0) as usize).max(o), (hi.max(0.0) as usize + 1).min(o + TILE).min(n))
        };
        let ((x0, x1), (y0, y1)) = (bound(0, ox, self.w), bound(1, oy, self.h));
        let s = t.source;
        for y in y0..y1 {
            let fy = y as f32 + 0.5;
            for x in x0..x1 {
                let fx = x as f32 + 0.5;
                let l: [f32; 3] = std::array::from_fn(|i| e[i][0] * fx + e[i][1] * fy + e[i][2]);
                if l.iter().any(|l| *l < -1e-5) {
                    continue;
                }
                let iz: f32 = (0..3).map(|i| l[i] * t.attr[i][0]).sum();
                let i = (y - oy) * TILE + x - ox;
                if iz <= z[i] {
                    continue;
                }
                let depth = 1.0 / iz;
                if depth < self.near || depth > self.far || !pass(fx, fy, depth) {
                    continue;
                }
                let v: [f32; 9] = std::array::from_fn(|k| (0..3).map(|i| l[i] * t.attr[i][k]).sum::<f32>() * depth);
                let mut rgb = [v[3], v[4], v[5]];
                if let Some(tex) = s.texture {
                    let texel = self.textures[tex].sample(v[1], v[2]);
                    if texel[3] < s.cutoff {
                        continue;
                    }
                    (0..3).for_each(|c| rgb[c] *= texel[c]);
                }
                let glow = s.glow_texture.map_or([1.0; 4], |g| self.textures[g].sample(v[1], v[2]));
                (0..3).for_each(|c| rgb[c] += v[6 + c] * glow[c]);
                z[i] = iz;
                color[i] = rgb;
            }
        }
    }
}

impl Texture {
    /// Bilinear, sich wiederholend; Farbe linear.
    fn sample(&self, u: f32, v: f32) -> [f32; 4] {
        let table = linear_table();
        let (x, y) = (u.rem_euclid(1.0) * self.w as f32 - 0.5, v.rem_euclid(1.0) * self.h as f32 - 0.5);
        let (fx, fy) = (x - x.floor(), y - y.floor());
        let wrap = |v: f32, n: usize| (v.floor() as isize).rem_euclid(n as isize) as usize;
        let (x0, y0) = (wrap(x, self.w), wrap(y, self.h));
        let (x1, y1) = ((x0 + 1) % self.w, (y0 + 1) % self.h);
        let at = |x: usize, y: usize| {
            let p = &self.rgba[(y * self.w + x) * 4..][..4];
            [table[p[0] as usize], table[p[1] as usize], table[p[2] as usize], p[3] as f32 / 255.0]
        };
        let (a, b, c, d) = (at(x0, y0), at(x1, y0), at(x0, y1), at(x1, y1));
        std::array::from_fn(|i| (a[i] * (1.0 - fx) + b[i] * fx) * (1.0 - fy) + (c[i] * (1.0 - fx) + d[i] * fx) * fy)
    }
}

fn parse(bytes: &[u8]) -> Result<Mesh, String> {
    let doc = gltf::Gltf::from_slice(bytes).map_err(|e| format!("keine lesbare .glb-Datei: {e}"))?;
    let blob = doc.blob.as_deref().ok_or("nur .glb mit eingebetteten Daten wird gelesen")?;
    if doc.buffers().any(|b| !matches!(b.source(), gltf::buffer::Source::Bin) || b.length() > blob.len()) {
        return Err("nur .glb mit eingebetteten Daten wird gelesen".into());
    }
    if doc.textures().count() > MAX_TEXTURES {
        return Err(format!("höchstens {MAX_TEXTURES} Texturen"));
    }
    let mut textures = Vec::new();
    let mut texels = 0;
    for image in doc.images() {
        let gltf::image::Source::View { view, .. } = image.source() else { return Err("Texturen müssen in der .glb-Datei liegen".into()) };
        let data = blob.get(view.offset()..view.offset() + view.length()).ok_or("Textur liegt außerhalb der Datei")?;
        let t = decode(data)?;
        texels += t.w * t.h;
        if texels > MAX_TEXELS || textures.len() >= MAX_TEXTURES {
            return Err("Texturen sind zu groß".into());
        }
        textures.push(t);
    }
    let mut mesh = Mesh { triangles: Vec::new(), textures, camera: None };
    let scene = doc.default_scene().or_else(|| doc.scenes().next()).ok_or("Datei ohne Szene")?;
    let identity = std::array::from_fn(|i| std::array::from_fn(|j| (i == j) as u8 as f32));
    let mut stack: Vec<(gltf::Node<'_>, Matrix, usize)> = scene.nodes().map(|n| (n, identity, 0)).collect();
    let mut visited = 0;
    while let Some((node, parent, level)) = stack.pop() {
        visited += 1;
        if level > 64 || visited > 100_000 {
            return Err("Szene ist zu tief oder zu groß".into());
        }
        let m = multiply(&parent, &node.transform().matrix());
        stack.extend(node.children().map(|c| (c, m, level + 1)));
        if mesh.camera.is_none()
            && let Some(camera) = node.camera()
            && let gltf::camera::Projection::Perspective(p) = camera.projection()
        {
            // glTF-Kameras blicken entlang -Z, +Y ist oben.
            let eye = transform(&m, [0.0; 3], 1.0);
            let forward = transform(&m, [0.0, 0.0, -1.0], 0.0);
            let fov = 2.0 * ((p.yfov() * 0.5).tan() * 16.0 / 9.0).atan();
            mesh.camera = Some((eye, std::array::from_fn(|i| eye[i] + forward[i]), transform(&m, [0.0, 1.0, 0.0], 0.0), fov.to_degrees()));
        }
        let Some(parts) = node.mesh() else { continue };
        for part in parts.primitives() {
            add(&mut mesh, &part, &m, blob)?;
        }
    }
    if mesh.triangles.is_empty() {
        return Err("keine Dreiecke in der Datei".into());
    }
    Ok(mesh)
}

fn add(mesh: &mut Mesh, part: &gltf::Primitive<'_>, m: &Matrix, blob: &[u8]) -> Result<(), String> {
    if part.mode() != gltf::mesh::Mode::Triangles {
        return Ok(());
    }
    let reader = part.reader(|_| Some(blob));
    let Some(positions) = reader.read_positions() else { return Ok(()) };
    let positions: Vec<[f32; 3]> = positions.map(|p| transform(m, p, 1.0)).collect();
    let indices: Vec<u32> = reader.read_indices().map_or_else(|| (0..positions.len() as u32).collect(), |i| i.into_u32().collect());
    let material = part.material();
    let pbr = material.pbr_metallic_roughness();
    let base = pbr.base_color_texture();
    let glow_texture = material.emissive_texture();
    let uv_set = base.as_ref().map(|t| t.tex_coord()).or_else(|| glow_texture.as_ref().map(|t| t.tex_coord())).unwrap_or(0);
    let uvs: Vec<[f32; 2]> = reader.read_tex_coords(uv_set).map(|t| t.into_f32().collect()).unwrap_or_default();
    let colors: Vec<[f32; 4]> = reader.read_colors(0).map(|c| c.into_rgba_f32().collect()).unwrap_or_default();
    let factor = pbr.base_color_factor();
    let strength = material.emissive_strength().unwrap_or(1.0);
    let glow = material.emissive_factor().map(|v| v * strength);
    let unlit = material.unlit();
    let cutoff = match material.alpha_mode() {
        AlphaMode::Opaque => -1.0,
        AlphaMode::Mask => material.alpha_cutoff().unwrap_or(0.5),
        AlphaMode::Blend => 0.5,
    };
    // Vollständig durchsichtig gemeintes Material ohne Textur weglassen.
    if base.is_none() && factor[3] < cutoff {
        return Ok(());
    }
    let image = |t: gltf::Texture<'_>| Some(t.source().index()).filter(|i| *i < mesh.textures.len());
    let texture = base.and_then(|t| image(t.texture()));
    let glow_texture = glow_texture.and_then(|t| image(t.texture()));
    for face in indices.as_chunks::<3>().0 {
        if face.iter().any(|i| *i as usize >= positions.len()) {
            return Err("Index außerhalb der Eckenliste".into());
        }
        let p = face.map(|i| positions[i as usize]);
        if p.iter().flatten().any(|v| !v.is_finite()) {
            continue;
        }
        let shade = if unlit { 1.0 } else { shading(p) };
        let v = std::array::from_fn(|k| {
            let i = face[k] as usize;
            let c = colors.get(i).copied().unwrap_or([1.0; 4]);
            Vertex { pos: p[k], uv: uvs.get(i).copied().unwrap_or_default(), color: std::array::from_fn(|j| factor[j] * c[j] * shade), glow }
        });
        if mesh.triangles.len() >= MAX_TRIANGLES {
            return Err(format!("höchstens {MAX_TRIANGLES} Dreiecke"));
        }
        mesh.triangles.push(Triangle { v, texture, glow_texture, cutoff });
    }
    Ok(())
}

/// Helligkeit einer Fläche aus ihrer Lage zu einem festen Licht von schräg oben.
fn shading(p: [[f32; 3]; 3]) -> f32 {
    let (a, b): ([f32; 3], [f32; 3]) = (std::array::from_fn(|i| p[1][i] - p[0][i]), std::array::from_fn(|i| p[2][i] - p[0][i]));
    let n = [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
    let len = dot(n, n).sqrt();
    if len < 1e-12 { 1.0 } else { 0.45 + 0.55 * (dot(n, [0.35, 0.82, 0.45]) / len).abs() }
}

/// PNG oder JPEG aus dem Speicher nach RGBA.
fn decode(data: &[u8]) -> Result<Texture, String> {
    let decoder = match data {
        [0x89, b'P', b'N', b'G', ..] => "pngdec",
        [0xff, 0xd8, ..] => "jpegdec",
        _ => return Err("Texturen müssen PNG oder JPEG sein".into()),
    };
    // Maße vor dem Dekodieren prüfen (PNG: feste Stelle im Kopf).
    if decoder == "pngdec" {
        let side = |at: usize| data.get(at..at + 4).map_or(u32::MAX, |b| u32::from_be_bytes([b[0], b[1], b[2], b[3]]));
        if side(16) > MAX_TEXTURE_EDGE as u32 || side(20) > MAX_TEXTURE_EDGE as u32 {
            return Err("Textur ist zu groß".into());
        }
    }
    let pipe = gst::parse::launch(&format!("appsrc name=src ! {decoder} ! videoconvert ! video/x-raw,format=RGBA ! appsink name=sink sync=false"))
        .map_err(|e| format!("Textur: {e}"))?
        .downcast::<gst::Pipeline>()
        .map_err(|_| "Textur: keine Pipeline".to_string())?;
    let src = pipe.by_name("src").and_then(|e| e.downcast::<AppSrc>().ok()).ok_or("appsrc fehlt")?;
    let sink = pipe.by_name("sink").and_then(|e| e.downcast::<AppSink>().ok()).ok_or("appsink fehlt")?;
    src.set_caps(Some(&gst::Caps::builder(if decoder == "pngdec" { "image/png" } else { "image/jpeg" }).build()));
    let run = || {
        pipe.set_state(gst::State::Playing).map_err(|e| format!("Textur: {e}"))?;
        src.push_buffer(gst::Buffer::from_slice(data.to_vec())).map_err(|e| format!("Textur: {e}"))?;
        src.end_of_stream().map_err(|e| format!("Textur: {e}"))?;
        let sample = sink.try_pull_sample(gst::ClockTime::from_seconds(20)).ok_or("Textur nicht lesbar")?;
        let s = sample.caps().and_then(|c| c.structure(0)).ok_or("Textur ohne Format")?;
        let (w, h) = (s.get::<i32>("width").unwrap_or(0), s.get::<i32>("height").unwrap_or(0));
        if !(1..=MAX_TEXTURE_EDGE).contains(&w) || !(1..=MAX_TEXTURE_EDGE).contains(&h) {
            return Err("Textur ist zu groß".to_string());
        }
        let map = sample.buffer().ok_or("Textur leer")?.map_readable().map_err(|e| format!("Textur: {e}"))?;
        let (w, h) = (w as usize, h as usize);
        if map.len() < w * h * 4 {
            return Err("Textur unvollständig".into());
        }
        Ok(Texture { w, h, rgba: map[..w * h * 4].to_vec() })
    };
    let out = run();
    let _ = pipe.set_state(gst::State::Null);
    out
}

type Matrix = [[f32; 4]; 4];

/// Spaltenweise wie in glTF: erst `b`, dann `a`.
fn multiply(a: &Matrix, b: &Matrix) -> Matrix {
    std::array::from_fn(|c| std::array::from_fn(|r| (0..4).map(|k| a[k][r] * b[c][k]).sum()))
}

fn transform(m: &Matrix, p: [f32; 3], w: f32) -> [f32; 3] {
    std::array::from_fn(|r| m[0][r] * p[0] + m[1][r] * p[1] + m[2][r] * p[2] + m[3][r] * w)
}

fn dot(a: [f32; 3], b: [f32; 3]) -> f32 {
    a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
}

fn linear_table() -> &'static [f32; 256] {
    static T: std::sync::OnceLock<[f32; 256]> = std::sync::OnceLock::new();
    T.get_or_init(|| {
        std::array::from_fn(|i| {
            let v = i as f32 / 255.0;
            if v <= 0.04045 { v / 12.92 } else { ((v + 0.055) / 1.055).powf(2.4) }
        })
    })
}

fn srgb_table() -> &'static [u8; 4096] {
    static T: std::sync::OnceLock<[u8; 4096]> = std::sync::OnceLock::new();
    T.get_or_init(|| {
        std::array::from_fn(|i| {
            let v = i as f32 / 4095.0;
            let s = if v <= 0.003_130_8 { v * 12.92 } else { 1.055 * v.powf(1.0 / 2.4) - 0.055 };
            (s * 255.0 + 0.5) as u8
        })
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    /// `.glb` aus Rechtecken: (Mitte, halbe Breite, halbe Höhe, lineare Farbe), alle „unlit“ und zur Kamera gewandt.
    fn glb(quads: &[([f32; 3], f32, f32, [f32; 3])]) -> Vec<u8> {
        let mut bin = Vec::new();
        let (mut views, mut accessors, mut meshes, mut materials, mut nodes) = (Vec::new(), Vec::new(), Vec::new(), Vec::new(), Vec::new());
        for (i, (c, w, h, rgb)) in quads.iter().enumerate() {
            let corners = [[-1.0, -1.0], [1.0, -1.0], [1.0, 1.0], [-1.0, -1.0], [1.0, 1.0], [-1.0, 1.0]];
            let points: Vec<[f32; 3]> = corners.iter().map(|k| [k[0] * w, k[1] * h, 0.0]).collect();
            views.push(format!(r#"{{"buffer":0,"byteOffset":{},"byteLength":72}}"#, bin.len()));
            points.iter().flatten().for_each(|v| bin.extend_from_slice(&v.to_le_bytes()));
            accessors.push(format!(r#"{{"bufferView":{i},"componentType":5126,"count":6,"type":"VEC3","min":[{},{},0],"max":[{w},{h},0]}}"#, -w, -h));
            materials.push(format!(r#"{{"pbrMetallicRoughness":{{"baseColorFactor":[{},{},{},1]}},"extensions":{{"KHR_materials_unlit":{{}}}}}}"#, rgb[0], rgb[1], rgb[2]));
            meshes.push(format!(r#"{{"primitives":[{{"attributes":{{"POSITION":{i}}},"material":{i}}}]}}"#));
            nodes.push(format!(r#"{{"mesh":{i},"translation":[{},{},{}]}}"#, c[0], c[1], c[2]));
        }
        let list: Vec<String> = (0..quads.len()).map(|i| i.to_string()).collect();
        let mut json = format!(
            r#"{{"asset":{{"version":"2.0"}},"extensionsUsed":["KHR_materials_unlit"],"scene":0,"scenes":[{{"nodes":[{}]}}],"nodes":[{}],"meshes":[{}],"materials":[{}],"accessors":[{}],"bufferViews":[{}],"buffers":[{{"byteLength":{}}}]}}"#,
            list.join(","), nodes.join(","), meshes.join(","), materials.join(","), accessors.join(","), views.join(","), bin.len()
        );
        while !json.len().is_multiple_of(4) {
            json.push(' ');
        }
        let mut out = b"glTF".to_vec();
        for v in [2, (12 + 8 + json.len() + 8 + bin.len()) as u32, json.len() as u32, 0x4E4F_534A] {
            out.extend_from_slice(&v.to_le_bytes());
        }
        out.extend_from_slice(json.as_bytes());
        for v in [bin.len() as u32, 0x004E_4942] {
            out.extend_from_slice(&v.to_le_bytes());
        }
        out.extend(bin);
        out
    }

    /// glTF-Achsen: y oben, Blick nach -z.
    const CAM: Camera = Camera { eye: [0.0; 3], target: [0.0, 0.0, -1.0], up: [0.0, 1.0, 0.0], fov: 90.0, near: 0.0, far: 1e9 };

    #[test]
    fn places_splits_and_shows_what_is_behind() {
        // Rote Wand hinten, grünes Feld rechts oben davor.
        let mesh = Mesh::read_glb(&glb(&[([0.0, 0.0, -4.0], 8.0, 8.0, [1.0, 0.0, 0.0]), ([0.5, 0.5, -2.0], 0.25, 0.25, [0.0, 1.0, 0.0])])).unwrap();
        assert_eq!(mesh.len(), 4);
        let r = mesh.render(&CAM, 160, 90, 0.0, Split { depth: 3.0, floor: None }, 2).unwrap();
        let px = |p: &Picture, x: usize, y: usize| p.rgba[(y * p.w + x) * 4..][..4].to_vec();
        // Brennweite 80: das grüne Feld liegt bei x = 100, y = 25.
        let front = r.front.unwrap();
        assert_eq!(px(&front, 100, 25), [0, 255, 0, 255]);
        assert_eq!(px(&front, 40, 45)[3], 0);
        assert_eq!(px(&r.back, 100, 25), [255, 0, 0, 255]);
        assert!((r.depth[25 * 160 + 100] - 2.0).abs() < 1e-3 && (r.depth[45 * 160 + 40] - 4.0).abs() < 1e-3);
        assert!(r.holes < 0.01, "{}", r.holes);
        // Boden bei y = 0,8: das Feld (y bis 0,75) zählt zum Boden.
        let below = mesh.render(&CAM, 160, 90, 0.0, Split { depth: 3.0, floor: Some(([0.0, 0.8, 0.0], 0.0)) }, 1).unwrap();
        assert!(below.front.is_none());
        assert_eq!(px(&below.back, 100, 25), [0, 255, 0, 255]);
    }

    #[test]
    fn clips_at_the_camera_and_rejects_broken_files() {
        // Fläche teils hinter der Kamera darf weder abstürzen noch alles überdecken.
        let mesh = Mesh::read_glb(&glb(&[([0.0, -1.0, 0.0], 5.0, 0.1, [1.0, 1.0, 1.0])])).unwrap();
        mesh.render(&CAM, 64, 36, 0.2, Split::default(), 1).unwrap();
        assert!(Mesh::read_glb(b"glTFxxxx").is_err());
        assert!(Mesh::read_glb(b"ply\n").is_err());
        let good = glb(&[([0.0, 0.0, -1.0], 1.0, 1.0, [1.0; 3])]);
        assert!(Mesh::read_glb(&good[..good.len() - 8]).is_err());
    }
}
