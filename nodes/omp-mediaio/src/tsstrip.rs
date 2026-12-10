//! Eingebrannter Zeitstempel im Bild (Latenzmessung): ein Streifen aus 49 Zellen über die volle Breite in der obersten 1/40 der
//! Bildhöhe — 1 Marker (immer hell) + 44 Bit Epoch-Millisekunden (Systemuhr) + 4 Bit Prüfsumme (Summe der 11 Nibbles mod 16).
//! Relativ zur Bildgröße, übersteht deshalb Skalierung und Videokompression. Dasselbe Format zeichnet `camera.html` des
//! WebRTC-Gateways. Schreiber und Leser auf verschiedenen Rechnern brauchen synchrone Uhren.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

const CELLS: usize = 49;
const HEIGHT_DIVISOR: usize = 40;
const TS_MASK: u64 = (1 << 44) - 1;
const WINDOW: usize = 50;
/// Ohne neue Messung länger als so lange gilt der Wert als veraltet.
const STALE: Duration = Duration::from_secs(3);

pub fn epoch_ms() -> u64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0)
}

/// Zahl der Bildzeilen, die der Streifen belegt.
pub fn rows(height: usize) -> usize {
    (height / HEIGHT_DIVISOR).max(2)
}

fn checksum(ts: u64) -> u64 {
    (0..11).map(|k| (ts >> (4 * k)) & 0xf).sum::<u64>() % 16
}

/// Ist die Zelle hell, in der die Bildspalte `x` liegt?
fn cell_on(ts: u64, x: usize, width: usize) -> bool {
    match x * CELLS / width {
        0 => true,
        cell @ 1..=44 => (ts >> (44 - cell)) & 1 == 1,
        cell => (checksum(ts) >> (48 - cell)) & 1 == 1,
    }
}

/// Zeichnet den Streifen in ein v210-Bild (10 Bit 4:2:2, Farbe im Streifen neutral). `false`, wenn Bild oder Puffer zu klein.
pub fn draw_v210(frame: &mut [u8], width: usize, height: usize, ts_ms: u64) -> bool {
    let stride = width.div_ceil(48) * 128;
    let rows = rows(height);
    if width < CELLS * 2 || frame.len() < stride * rows {
        return false;
    }
    let ts = ts_ms & TS_MASK;
    let luma = |x: usize| -> u32 { if x < width && cell_on(ts, x, width) { 940 } else { 64 } };
    const C: u32 = 512;
    for row in frame.chunks_mut(stride).take(rows) {
        for (g, group) in row.chunks_exact_mut(16).take(width.div_ceil(6)).enumerate() {
            let x = g * 6;
            let words = [
                C | (luma(x) << 10) | (C << 20),
                luma(x + 1) | (C << 10) | (luma(x + 2) << 20),
                C | (luma(x + 3) << 10) | (C << 20),
                luma(x + 4) | (C << 10) | (luma(x + 5) << 20),
            ];
            for (dst, w) in group.chunks_exact_mut(4).zip(words) {
                dst.copy_from_slice(&w.to_le_bytes());
            }
        }
    }
    true
}

/// Zeichnet den Streifen in eine 8-Bit-Luma-Ebene (planare Formate; die Farbebenen setzt der Aufrufer neutral).
pub fn draw_luma8(luma: &mut [u8], stride: usize, width: usize, height: usize, ts_ms: u64) -> bool {
    let rows = rows(height);
    if width < CELLS * 2 || stride < width || luma.len() < stride * rows {
        return false;
    }
    let ts = ts_ms & TS_MASK;
    for row in luma.chunks_mut(stride).take(rows) {
        for (x, px) in row.iter_mut().take(width).enumerate() {
            *px = if cell_on(ts, x, width) { 235 } else { 16 };
        }
    }
    true
}

/// 8-Bit-Luma eines v210-Pixels.
fn v210_luma(frame: &[u8], stride: usize, x: usize, y: usize) -> Option<u8> {
    const POS: [(usize, u32); 6] = [(0, 10), (1, 0), (1, 20), (2, 10), (3, 0), (3, 20)];
    let (word, shift) = POS[x % 6];
    let at = y * stride + x / 6 * 16 + word * 4;
    let w = u32::from_le_bytes(frame.get(at..at + 4)?.try_into().ok()?);
    Some(((w >> shift) & 0x3ff).checked_shr(2)? as u8)
}

fn decode(width: usize, height: usize, luma: impl Fn(usize, usize) -> Option<u8>) -> Option<u64> {
    if width < CELLS * 2 || height < HEIGHT_DIVISOR {
        return None;
    }
    let y0 = (height / HEIGHT_DIVISOR / 2).max(1);
    let cell_w = width as f64 / CELLS as f64;
    let half = ((cell_w / 4.0) as usize).max(1);
    let mut bits = [false; CELLS];
    for (i, bit) in bits.iter_mut().enumerate() {
        let cx = ((i as f64 + 0.5) * cell_w) as usize;
        let (mut sum, mut n) = (0u32, 0u32);
        for y in y0.saturating_sub(1)..=(y0 + 1).min(height - 1) {
            for x in cx.saturating_sub(half)..=(cx + half).min(width - 1) {
                sum += u32::from(luma(x, y)?);
                n += 1;
            }
        }
        // Schwelle mittig zwischen Schwarz (16) und Weiß (235).
        *bit = sum / n.max(1) > 126;
    }
    if !bits[0] {
        return None;
    }
    let value = |r: std::ops::Range<usize>| bits[r].iter().fold(0u64, |acc, b| (acc << 1) | u64::from(*b));
    let ts = value(1..45);
    (checksum(ts) == value(45..49)).then_some(ts)
}

/// Liest den Streifen aus einer 8-Bit-Luma-Ebene; `None` ohne gültigen Marker/Prüfsumme.
pub fn decode_luma8(luma: &[u8], stride: usize, width: usize, height: usize) -> Option<u64> {
    decode(width, height, |x, y| luma.get(y * stride + x).copied())
}

/// Wie [`decode_luma8`] für ein v210-Bild.
pub fn decode_v210(frame: &[u8], width: usize, height: usize) -> Option<u64> {
    let stride = width.div_ceil(48) * 128;
    decode(width, height, |x, y| v210_luma(frame, stride, x, y))
}

/// Gleitendes Fenster der zuletzt gemessenen Latenzen (ms).
#[derive(Default)]
pub struct LatencyWindow {
    window: VecDeque<f64>,
    last_at: Option<Instant>,
}

impl LatencyWindow {
    /// Nimmt den gelesenen Zeitstempel an; unplausible Abstände (über eine Minute) werden verworfen.
    pub fn observe(&mut self, ts_ms: u64) {
        let ms = epoch_ms() as f64 - ts_ms as f64;
        if ms.abs() >= 60_000.0 {
            return;
        }
        if self.window.len() == WINDOW {
            self.window.pop_front();
        }
        self.window.push_back(ms);
        self.last_at = Some(Instant::now());
    }

    /// (Mittel, Letzter, Maximum); `None` ohne frische Messung.
    pub fn snapshot(&self) -> Option<(f64, f64, f64)> {
        if self.last_at?.elapsed() > STALE {
            return None;
        }
        let last = *self.window.back()?;
        let avg = self.window.iter().sum::<f64>() / self.window.len() as f64;
        Some((avg, last, self.window.iter().copied().fold(f64::MIN, f64::max)))
    }

    pub fn clear(&mut self) {
        self.window.clear();
        self.last_at = None;
    }
}

// ---- Pegeltreppe (Bildqualität) ------------------------------------------------------------------------------------

/// Sollwerte der Treppenfelder (8-Bit-Luma, Schwarz 16 … Weiß 235).
pub const LEVELS: [u8; 6] = [16, 60, 104, 148, 192, 235];

/// Zeilenbereich der Treppe: ein Zehntel der Bildhöhe, unterhalb des Zeitstempels.
fn wedge_rows(height: usize) -> std::ops::Range<usize> {
    height / 10..height / 5
}

/// Zeichnet die Pegeltreppe (volle Breite, neutrale Farbe) in ein v210-Bild.
pub fn draw_levels_v210(frame: &mut [u8], width: usize, height: usize) -> bool {
    let stride = width.div_ceil(48) * 128;
    let rows = wedge_rows(height);
    if width < LEVELS.len() * 8 || frame.len() < stride * rows.end {
        return false;
    }
    let luma = |x: usize| -> u32 { u32::from(LEVELS[(x * LEVELS.len() / width).min(LEVELS.len() - 1)]) << 2 };
    const C: u32 = 512;
    for row in frame.chunks_mut(stride).take(rows.end).skip(rows.start) {
        for (g, group) in row.chunks_exact_mut(16).take(width.div_ceil(6)).enumerate() {
            let x = g * 6;
            let words = [
                C | (luma(x) << 10) | (C << 20),
                luma(x + 1) | (C << 10) | (luma(x + 2) << 20),
                C | (luma(x + 3) << 10) | (C << 20),
                luma(x + 4) | (C << 10) | (luma(x + 5) << 20),
            ];
            for (dst, w) in group.chunks_exact_mut(4).zip(words) {
                dst.copy_from_slice(&w.to_le_bytes());
            }
        }
    }
    true
}

/// Wie [`draw_levels_v210`] für eine 8-Bit-Luma-Ebene.
pub fn draw_levels_luma8(luma: &mut [u8], stride: usize, width: usize, height: usize) -> bool {
    let rows = wedge_rows(height);
    if width < LEVELS.len() * 8 || stride < width || luma.len() < stride * rows.end {
        return false;
    }
    for row in luma.chunks_mut(stride).take(rows.end).skip(rows.start) {
        for (x, px) in row.iter_mut().take(width).enumerate() {
            *px = LEVELS[x * LEVELS.len() / width];
        }
    }
    true
}

/// Gemessene Mittelwerte der Treppenfelder eines v210-Bildes. `None`, wenn dort keine Treppe liegt (Werte nicht streng
/// steigend oder Kontrast zu klein).
pub fn measure_levels_v210(frame: &[u8], width: usize, height: usize) -> Option<[f64; 6]> {
    let stride = width.div_ceil(48) * 128;
    let rows = wedge_rows(height);
    let patch = width / LEVELS.len();
    if patch < 8 || rows.len() < 4 {
        return None;
    }
    let mut out = [0.0f64; 6];
    for (i, value) in out.iter_mut().enumerate() {
        // Mittleres Viertel jedes Felds, damit Kanten (Skalierung, Kompression) nicht mitzählen.
        let (mut sum, mut n) = (0u64, 0u64);
        for y in (rows.start + rows.len() / 4)..(rows.end - rows.len() / 4) {
            for x in (i * patch + patch * 3 / 8)..(i * patch + patch * 5 / 8) {
                sum += u64::from(v210_luma(frame, stride, x, y)?);
                n += 1;
            }
        }
        *value = sum as f64 / n.max(1) as f64;
    }
    (out.windows(2).all(|w| w[1] - w[0] > 10.0)).then_some(out)
}

// ---- Fehlende und doppelte Bilder aus den Zeitstempeln --------------------------------------------------------------

/// Zählt anhand aufeinanderfolgender Zeitstempel wiederholte und fehlende Bilder.
#[derive(Default, Clone, Copy)]
pub struct Continuity {
    last: Option<u64>,
    pub frames: u64,
    pub repeated: u64,
    pub missing: u64,
}

impl Continuity {
    /// `period_ms`: Soll-Bildabstand. Sprünge über 5 s (Quelle neu gestartet) zählen nicht als Verlust.
    pub fn observe(&mut self, ts_ms: u64, period_ms: f64) {
        self.frames += 1;
        if let Some(last) = self.last {
            let gap = ts_ms as f64 - last as f64;
            if gap == 0.0 {
                self.repeated += 1;
            } else if period_ms > 0.0 && gap > period_ms * 1.5 && gap < 5000.0 {
                self.missing += (gap / period_ms).round() as u64 - 1;
            }
        }
        self.last = Some(ts_ms);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn v210_roundtrip_in_several_sizes() {
        for (w, h) in [(640usize, 480usize), (1280, 720), (1920, 1080), (3840, 2160)] {
            let ts = 1_797_000_000_123;
            let mut f = vec![0u8; w.div_ceil(48) * 128 * h];
            assert!(draw_v210(&mut f, w, h, ts));
            assert_eq!(decode_v210(&f, w, h), Some(ts), "{w}x{h}");
        }
    }

    #[test]
    fn luma_roundtrip_and_no_strip() {
        let (w, h) = (640, 360);
        let mut f = vec![0u8; w * h];
        assert_eq!(decode_luma8(&f, w, w, h), None);
        assert!(draw_luma8(&mut f, w, w, h, 42));
        assert_eq!(decode_luma8(&f, w, w, h), Some(42));
        f.fill(235);
        assert_eq!(decode_luma8(&f, w, w, h), None, "weißes Bild ist kein Zeitstempel");
    }

    #[test]
    fn window_ignores_implausible_values() {
        let mut win = LatencyWindow::default();
        win.observe(1);
        assert!(win.snapshot().is_none());
        win.observe(epoch_ms() - 100);
        let (avg, _, _) = win.snapshot().expect("frisch");
        assert!((100.0..1000.0).contains(&avg), "{avg}");
    }

    #[test]
    fn levels_are_measured_and_absence_is_reported() {
        let (w, h) = (1280usize, 720usize);
        let mut f = vec![0u8; w.div_ceil(48) * 128 * h];
        assert_eq!(measure_levels_v210(&f, w, h), None);
        assert!(draw_levels_v210(&mut f, w, h));
        let m = measure_levels_v210(&f, w, h).expect("Treppe");
        for (got, want) in m.iter().zip(LEVELS) {
            assert!((got - f64::from(want)).abs() < 1.0, "{got} {want}");
        }
    }

    #[test]
    fn continuity_counts_repeats_and_gaps() {
        let mut c = Continuity::default();
        for ts in [0u64, 40, 80, 80, 200, 240, 90_000] {
            c.observe(ts, 40.0);
        }
        assert_eq!((c.frames, c.repeated, c.missing), (7, 1, 2));
    }
}
