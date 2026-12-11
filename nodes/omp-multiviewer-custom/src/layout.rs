//! Anordnung auf der Leinwand: Pegelleisten an den vier Kanten, die verbleibende Videofläche, Raster-Modus und das
//! Einpassen eines freien Layouts. Reine Rechnung ohne GStreamer. Der Editor bildet sie in JavaScript nach
//! (`ui/bundle.js`), `ui/geometry_test.ts` prüft beide gegen dieselben Fälle.

use serde::{Deserialize, Serialize};

pub const MAX_GRID: u32 = 36;
pub const MAX_METERS: usize = 64;

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
pub struct Rect {
    pub x: i32,
    pub y: i32,
    pub width: u32,
    pub height: u32,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Edge {
    Left,
    Right,
    Top,
    Bottom,
}

/// Richtung des Pegelbalkens (nicht die der Leiste).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Orientation {
    Horizontal,
    Vertical,
}

/// Seite eines an eine Kachel gekoppelten Pegels.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Side {
    Left,
    #[default]
    Right,
}

/// Teilt eine Kachel in Bild und senkrechte Pegelleiste: das Bild wird seitenrichtig verkleinert und senkrecht
/// zentriert, die Leiste wächst mit der Kanalzahl (höchstens gut ein Drittel der Kachel). `None` für Kacheln, in
/// denen kein lesbarer Pegel Platz hat.
pub fn pip_meter(tile: Rect, side: Side, channels: u32) -> Option<(Rect, Rect)> {
    if tile.width < 64 || tile.height < 36 {
        return None;
    }
    let margin = (tile.height / 90).max(2);
    let strip = ((tile.width / 80).max(3) * channels.max(1)).min(tile.width * 35 / 100);
    let width = tile.width - strip - 2 * margin;
    let height = (u64::from(width) * u64::from(tile.height) / u64::from(tile.width)) as u32;
    let (video_x, meter_x) = match side {
        Side::Right => (tile.x, tile.x + (width + margin) as i32),
        Side::Left => (tile.x + (strip + 2 * margin) as i32, tile.x + margin as i32),
    };
    let video = Rect { x: video_x, y: tile.y + ((tile.height - height) / 2) as i32, width, height };
    let meter = Rect { x: meter_x, y: tile.y + margin as i32, width: strip, height: tile.height - 2 * margin };
    Some((video, meter))
}

/// Balkenrichtung je Kante; Vorgabe: links/rechts senkrecht, oben/unten waagrecht.
#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Orientations {
    pub left: Orientation,
    pub right: Orientation,
    pub top: Orientation,
    pub bottom: Orientation,
}

impl Default for Orientations {
    fn default() -> Self {
        Orientations { left: Orientation::Vertical, right: Orientation::Vertical, top: Orientation::Horizontal, bottom: Orientation::Horizontal }
    }
}

impl Orientations {
    pub fn of(&self, edge: Edge) -> Orientation {
        match edge {
            Edge::Left => self.left,
            Edge::Right => self.right,
            Edge::Top => self.top,
            Edge::Bottom => self.bottom,
        }
    }
}

fn even(v: f64) -> i32 {
    (v.max(0.0) as i32) & !1
}

/// Höchstanteil der Leinwand, den eine Leiste belegen darf — die Kacheln verschwinden auch bei sehr vielen Pegeln nicht.
const MAX_STRIP_SHARE: f64 = 0.3;

/// Ordnet je Pegel (Kante in Eingabereihenfolge) eine Zelle an und liefert die für Kacheln verbleibende Fläche.
/// Oben/unten laufen über die volle Breite, links/rechts dazwischen. Maße skalieren mit der Leinwandhöhe (Bezug 720).
pub fn arrange_meters(canvas_width: u32, canvas_height: u32, edges: &[Edge], orientations: &Orientations) -> (Rect, Vec<Rect>) {
    let (cw, ch) = (canvas_width as f64, canvas_height as f64);
    let unit = ch / 720.0;
    let mut cells = vec![Rect { x: 0, y: 0, width: 2, height: 2 }; edges.len()];
    let members = |edge: Edge| edges.iter().enumerate().filter(|(_, e)| **e == edge).map(|(i, _)| i).collect::<Vec<_>>();

    // Oben/unten: (Spalten, Zeilen, Zellhöhe) — waagrechte Balken umbrechen, senkrechte stehen in einer Reihe.
    let horizontal_strip = |edge: Edge, n: usize| -> (usize, usize, i32) {
        if n == 0 {
            return (1, 0, 0);
        }
        let (cols, rows, wanted) = match orientations.of(edge) {
            Orientation::Horizontal => {
                let cols = ((cw / (300.0 * unit)).floor() as usize).clamp(1, n);
                (cols, n.div_ceil(cols), 40.0 * unit)
            }
            Orientation::Vertical => (n, 1, 160.0 * unit),
        };
        let cell = wanted.min(ch * MAX_STRIP_SHARE / rows as f64);
        (cols, rows, even(cell).max(2))
    };

    let mut top_height = 0;
    let mut bottom_height = 0;
    for edge in [Edge::Top, Edge::Bottom] {
        let ids = members(edge);
        let (cols, rows, cell_h) = horizontal_strip(edge, ids.len());
        if rows == 0 {
            continue;
        }
        let height = cell_h * rows as i32;
        let y0 = if edge == Edge::Top { 0 } else { canvas_height as i32 - height };
        let max_cell_w = match orientations.of(edge) {
            Orientation::Horizontal => cw / cols as f64,
            Orientation::Vertical => (48.0 * unit).min(cw / cols as f64),
        };
        let cell_w = even(max_cell_w).max(2);
        let x0 = even((cw - (cell_w * cols as i32) as f64) / 2.0);
        for (k, &i) in ids.iter().enumerate() {
            cells[i] = Rect { x: x0 + (k % cols) as i32 * cell_w, y: y0 + (k / cols) as i32 * cell_h, width: cell_w as u32, height: cell_h as u32 };
        }
        if edge == Edge::Top {
            top_height = height;
        } else {
            bottom_height = height;
        }
    }

    let middle_height = (canvas_height as i32 - top_height - bottom_height).max(2);
    let mut left_width = 0;
    let mut right_width = 0;
    for edge in [Edge::Left, Edge::Right] {
        let ids = members(edge);
        let n = ids.len();
        if n == 0 {
            continue;
        }
        let vertical = orientations.of(edge) == Orientation::Vertical;
        let (cell_w, cell_h) = if vertical {
            (even((40.0 * unit).min(cw * MAX_STRIP_SHARE / n as f64)).max(2), middle_height & !1)
        } else {
            (even((200.0 * unit).min(cw * MAX_STRIP_SHARE)).max(2), even((44.0 * unit).min(middle_height as f64 / n as f64)).max(2))
        };
        let width = if vertical { cell_w * n as i32 } else { cell_w };
        let x0 = if edge == Edge::Left { 0 } else { canvas_width as i32 - width };
        for (k, &i) in ids.iter().enumerate() {
            let (dx, dy) = if vertical { (k as i32 * cell_w, 0) } else { (0, k as i32 * cell_h) };
            cells[i] = Rect { x: x0 + dx, y: top_height + dy, width: cell_w as u32, height: cell_h as u32 };
        }
        if edge == Edge::Left {
            left_width = width;
        } else {
            right_width = width;
        }
    }

    let area = Rect {
        x: left_width,
        y: top_height,
        width: (canvas_width as i32 - left_width - right_width).max(2) as u32,
        height: middle_height as u32,
    };
    (area, cells)
}

/// `n` gleich große 16:9-Kacheln in `area`: Spalten = aufgerundete Wurzel, Block zentriert, unvollständige letzte Zeile
/// mittig.
pub fn grid_cells(n: u32, area: Rect) -> Vec<Rect> {
    if n == 0 {
        return Vec::new();
    }
    let cols = (n as f64).sqrt().ceil() as u32;
    let rows = n.div_ceil(cols);
    let tile_w = (area.width as f64 / cols as f64).min(area.height as f64 / rows as f64 * 16.0 / 9.0);
    let (w, h) = (even(tile_w).max(2), even(tile_w * 9.0 / 16.0).max(2));
    let y0 = area.y + even((area.height as i32 - h * rows as i32) as f64 / 2.0);
    (0..n)
        .map(|i| {
            let (col, row) = (i % cols, i / cols);
            let in_row = if row == rows - 1 { n - row * cols } else { cols };
            let x0 = area.x + even((area.width as i32 - w * in_row as i32) as f64 / 2.0);
            Rect { x: x0 + col as i32 * w, y: y0 + row as i32 * h, width: w as u32, height: h as u32 }
        })
        .collect()
}

/// Abbildung der Leinwand auf die Videofläche (gleichmäßig skaliert, zentriert) für frei angeordnete Kacheln.
#[derive(Debug, Clone, Copy, PartialEq, Serialize)]
pub struct Fit {
    pub x: f64,
    pub y: f64,
    pub scale: f64,
}

pub fn fit(canvas_width: u32, canvas_height: u32, area: Rect) -> Fit {
    let scale = (area.width as f64 / canvas_width as f64).min(area.height as f64 / canvas_height as f64);
    Fit {
        x: area.x as f64 + (area.width as f64 - canvas_width as f64 * scale) / 2.0,
        y: area.y as f64 + (area.height as f64 - canvas_height as f64 * scale) / 2.0,
        scale,
    }
}

impl Fit {
    pub fn apply(&self, r: Rect) -> Rect {
        // Ohne Pegel (Maßstab 1) bleiben die Koordinaten unverändert.
        if self.scale == 1.0 && self.x == 0.0 && self.y == 0.0 {
            return r;
        }
        Rect {
            x: (self.x + r.x as f64 * self.scale).round() as i32,
            y: (self.y + r.y as f64 * self.scale).round() as i32,
            width: (r.width as f64 * self.scale).round().max(2.0) as u32,
            height: (r.height as f64 * self.scale).round().max(2.0) as u32,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn overlap(a: Rect, b: Rect) -> bool {
        a.x < b.x + b.width as i32 && b.x < a.x + a.width as i32 && a.y < b.y + b.height as i32 && b.y < a.y + a.height as i32
    }

    fn inside(r: Rect, w: u32, h: u32) -> bool {
        r.x >= 0 && r.y >= 0 && r.x + r.width as i32 <= w as i32 && r.y + r.height as i32 <= h as i32
    }

    #[test]
    fn without_meters_the_whole_canvas_is_free() {
        let (area, cells) = arrange_meters(1280, 720, &[], &Orientations::default());
        assert_eq!(area, Rect { x: 0, y: 0, width: 1280, height: 720 });
        assert!(cells.is_empty());
        let r = Rect { x: 7, y: 9, width: 101, height: 57 };
        assert_eq!(fit(1280, 720, area).apply(r), r);
    }

    #[test]
    fn meters_never_overlap_each_other_or_the_video_area() {
        for orientation in [Orientation::Horizontal, Orientation::Vertical] {
            let o = Orientations { left: orientation, right: orientation, top: orientation, bottom: orientation };
            for per_edge in [1, 3, 8, 16] {
                let mut edges = Vec::new();
                for e in [Edge::Left, Edge::Right, Edge::Top, Edge::Bottom] {
                    edges.extend(std::iter::repeat_n(e, per_edge));
                }
                let (area, cells) = arrange_meters(1920, 1080, &edges, &o);
                assert!(inside(area, 1920, 1080) && area.width > 400 && area.height > 300, "{area:?}");
                for (i, c) in cells.iter().enumerate() {
                    assert!(inside(*c, 1920, 1080), "{orientation:?} {per_edge}: {c:?}");
                    assert!(!overlap(*c, area), "{orientation:?} {per_edge}: {c:?} / {area:?}");
                    assert!(cells.iter().skip(i + 1).all(|d| !overlap(*c, *d)), "{orientation:?} {per_edge}: {c:?}");
                }
            }
        }
    }

    #[test]
    fn grid_stays_in_area_without_overlap_for_all_counts() {
        let area = Rect { x: 80, y: 34, width: 1120, height: 652 };
        for n in 1..=MAX_GRID {
            let cells = grid_cells(n, area);
            assert_eq!(cells.len(), n as usize);
            for (i, c) in cells.iter().enumerate() {
                assert!(c.x >= area.x && c.x + c.width as i32 <= area.x + area.width as i32, "{n}: {c:?}");
                assert!(c.y >= area.y && c.y + c.height as i32 <= area.y + area.height as i32, "{n}: {c:?}");
                assert!(cells.iter().skip(i + 1).all(|d| !overlap(*c, *d)), "{n}: {c:?}");
            }
        }
    }

    #[test]
    fn grid_centres_an_incomplete_last_row() {
        let area = Rect { x: 0, y: 0, width: 1280, height: 720 };
        let c = grid_cells(3, area);
        assert_eq!((c[0].x, c[1].x, c[2].x), (0, 640, 320));
        assert_eq!(grid_cells(1, area), vec![area]);
    }
}
