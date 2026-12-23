//! Zeilenweise Umwandlung `v210` ↔ 10-Bit-Ebenen (`u16`, 4:2:2). Der Node rechnet in 10 Bit und immer nur mit einer Zeile, die
//! im L1-Cache liegt; ein ganzes entpacktes Bild gibt es nicht.
//!
//! Block: 6 Pixel in vier 32-Bit-Worten zu drei 10-Bit-Werten: `U0 Y0 V0 | Y1 U1 Y2 | V1 Y3 U2 | Y4 V2 Y5`.

/// Überhang der Zeilenpuffer in Werten (die SIMD-Wege schreiben je Block ein paar Werte über das Zeilenende).
pub const PAD: usize = 32;

/// Eine entpackte Zeile. `y` hat `width`, `u`/`v` haben `width / 2` gültige Werte, dazu [`PAD`].
#[derive(Clone)]
pub struct Row {
    pub y: Vec<u16>,
    pub u: Vec<u16>,
    pub v: Vec<u16>,
}

impl Row {
    pub fn new(width: usize) -> Row {
        Row { y: vec![64; width + PAD], u: vec![512; width / 2 + PAD], v: vec![512; width / 2 + PAD] }
    }
}

pub fn unpack(src: &[u8], row: &mut Row, width: usize) {
    let blocks = width.div_ceil(6);
    assert!(src.len() >= blocks * 16 && row.y.len() >= width + PAD && row.u.len() >= width / 2 + PAD && row.v.len() >= width / 2 + PAD);
    #[cfg(target_arch = "x86_64")]
    if std::arch::is_x86_feature_detected!("ssse3") {
        // SAFETY: SSSE3 vorhanden; Längen oben geprüft, der Überhang (höchstens 5 + 2 Werte) liegt im PAD.
        unsafe { x86::unpack(src, row, blocks) };
        return;
    }
    unpack_scalar(src, row, blocks);
}

fn unpack_scalar(src: &[u8], row: &mut Row, blocks: usize) {
    for (i, b) in src.chunks_exact(16).take(blocks).enumerate() {
        let w = |k: usize| u32::from_le_bytes([b[k * 4], b[k * 4 + 1], b[k * 4 + 2], b[k * 4 + 3]]);
        let f = |k: usize, s: u32| (w(k) >> s & 0x3ff) as u16;
        row.y[i * 6..i * 6 + 6].copy_from_slice(&[f(0, 10), f(1, 0), f(1, 20), f(2, 10), f(3, 0), f(3, 20)]);
        row.u[i * 3..i * 3 + 3].copy_from_slice(&[f(0, 0), f(1, 10), f(2, 20)]);
        row.v[i * 3..i * 3 + 3].copy_from_slice(&[f(0, 20), f(2, 0), f(3, 10)]);
    }
}

/// Packt eine Zeile; Werte müssen ≤ 1023 sein. Der Rest der v210-Zeile nach dem letzten Block wird genullt.
pub fn pack(row: &Row, dst: &mut [u8], width: usize) {
    let blocks = width.div_ceil(6);
    assert!(dst.len() >= blocks * 16 && row.y.len() >= width + PAD && row.u.len() >= width / 2 + PAD && row.v.len() >= width / 2 + PAD);
    #[cfg(target_arch = "x86_64")]
    if std::arch::is_x86_feature_detected!("ssse3") {
        // SAFETY: wie oben (gelesen wird bis 7 Werte über den letzten Block hinaus, liegt im PAD).
        unsafe { x86::pack(row, dst, blocks) };
        dst[blocks * 16..].fill(0);
        return;
    }
    pack_scalar(row, dst, blocks);
    dst[blocks * 16..].fill(0);
}

fn pack_scalar(row: &Row, dst: &mut [u8], blocks: usize) {
    for (i, o) in dst.chunks_exact_mut(16).take(blocks).enumerate() {
        let (y, u, v) = (&row.y[i * 6..], &row.u[i * 3..], &row.v[i * 3..]);
        let w = |a: u16, b: u16, c: u16| (a as u32 & 0x3ff) | (b as u32 & 0x3ff) << 10 | (c as u32 & 0x3ff) << 20;
        let words = [w(u[0], y[0], v[0]), w(y[1], u[1], y[2]), w(v[1], y[3], u[2]), w(y[4], v[2], y[5])];
        for (o, w) in o.chunks_exact_mut(4).zip(words) {
            o.copy_from_slice(&w.to_le_bytes());
        }
    }
}

#[cfg(target_arch = "x86_64")]
mod x86 {
    use super::Row;
    use std::arch::x86_64::*;

    /// Shuffle-Maske aus acht 16-Bit-Positionen (-1 = Null).
    const fn idx(p: [i8; 8]) -> [i8; 16] {
        let mut out = [-128i8; 16];
        let mut i = 0;
        while i < 8 {
            if p[i] >= 0 {
                out[i * 2] = p[i] * 2;
                out[i * 2 + 1] = p[i] * 2 + 1;
            }
            i += 1;
        }
        out
    }
    static Y_AB: [i8; 16] = idx([1, 2, -1, 5, 6, -1, -1, -1]);
    static Y_C: [i8; 16] = idx([-1, -1, 2, -1, -1, 6, -1, -1]);
    static UV_AB: [i8; 16] = idx([0, 3, -1, -1, -1, 4, 7, -1]);
    static UV_C: [i8; 16] = idx([-1, -1, 4, -1, 0, -1, -1, -1]);
    static AB_Y: [i8; 16] = idx([-1, 0, 1, -1, -1, 3, 4, -1]);
    static AB_UV: [i8; 16] = idx([0, -1, -1, 1, 5, -1, -1, 6]);
    static C_Y: [i8; 16] = idx([-1, -1, 2, -1, -1, -1, 5, -1]);
    static C_UV: [i8; 16] = idx([4, -1, -1, -1, 2, -1, -1, -1]);

    #[target_feature(enable = "ssse3")]
    unsafe fn mask(m: &[i8; 16]) -> __m128i {
        unsafe { _mm_loadu_si128(m.as_ptr().cast()) }
    }

    #[target_feature(enable = "ssse3")]
    pub unsafe fn unpack(src: &[u8], row: &mut Row, blocks: usize) {
        unsafe {
            let (yab, yc, cab, cc) = (mask(&Y_AB), mask(&Y_C), mask(&UV_AB), mask(&UV_C));
            let ten = _mm_set1_epi32(0x3ff);
            for i in 0..blocks {
                let w = _mm_loadu_si128(src.as_ptr().add(i * 16).cast());
                let ab = _mm_or_si128(_mm_and_si128(w, ten), _mm_slli_epi32(_mm_and_si128(_mm_srli_epi32(w, 10), ten), 16));
                let c = _mm_and_si128(_mm_srli_epi32(w, 20), ten);
                let y = _mm_or_si128(_mm_shuffle_epi8(ab, yab), _mm_shuffle_epi8(c, yc));
                let uv = _mm_or_si128(_mm_shuffle_epi8(ab, cab), _mm_shuffle_epi8(c, cc));
                _mm_storeu_si128(row.y.as_mut_ptr().add(i * 6).cast(), y);
                _mm_storel_epi64(row.u.as_mut_ptr().add(i * 3).cast(), uv);
                _mm_storel_epi64(row.v.as_mut_ptr().add(i * 3).cast(), _mm_unpackhi_epi64(uv, uv));
            }
        }
    }

    #[target_feature(enable = "ssse3")]
    pub unsafe fn pack(row: &Row, dst: &mut [u8], blocks: usize) {
        unsafe {
            let (aby, abc, cy, cc) = (mask(&AB_Y), mask(&AB_UV), mask(&C_Y), mask(&C_UV));
            let scale = _mm_set1_epi32(1024 << 16 | 1);
            for i in 0..blocks {
                let y = _mm_loadu_si128(row.y.as_ptr().add(i * 6).cast());
                let uv = _mm_unpacklo_epi64(
                    _mm_loadl_epi64(row.u.as_ptr().add(i * 3).cast()),
                    _mm_loadl_epi64(row.v.as_ptr().add(i * 3).cast()),
                );
                let ab = _mm_or_si128(_mm_shuffle_epi8(y, aby), _mm_shuffle_epi8(uv, abc));
                let c = _mm_or_si128(_mm_shuffle_epi8(y, cy), _mm_shuffle_epi8(uv, cc));
                let w = _mm_or_si128(_mm_madd_epi16(ab, scale), _mm_slli_epi32(c, 20));
                _mm_storeu_si128(dst.as_mut_ptr().add(i * 16).cast(), w);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use omp_mediaio::v210::stride;

    #[test]
    fn hin_und_zurueck_verlustfrei_und_simd_gleich_skalar() {
        for width in [48usize, 640, 720, 1280, 1920] {
            let mut x = 0x2545_f491u32;
            let mut src = vec![0u8; stride(width)];
            let mut planes = Row::new(width);
            for i in 0..width {
                x = x.wrapping_mul(1664525).wrapping_add(1013904223);
                planes.y[i] = (x >> 20 & 0x3ff) as u16;
                planes.u[i / 2] = (x >> 10 & 0x3ff) as u16;
                planes.v[i / 2] = (x >> 5 & 0x3ff) as u16;
            }
            pack(&planes, &mut src, width);
            let mut scalar = vec![0u8; stride(width)];
            pack_scalar(&planes, &mut scalar, width.div_ceil(6));
            assert!(src == scalar, "packen, Breite {width}");
            let (mut a, mut b) = (Row::new(width), Row::new(width));
            unpack(&src, &mut a, width);
            unpack_scalar(&src, &mut b, width.div_ceil(6));
            assert!(a.y[..width] == planes.y[..width] && b.y[..width] == planes.y[..width], "Y, Breite {width}");
            assert!(a.u[..width / 2] == planes.u[..width / 2] && a.v[..width / 2] == planes.v[..width / 2], "Farbe, Breite {width}");
            assert!(b.u[..width / 2] == planes.u[..width / 2] && b.v[..width / 2] == planes.v[..width / 2]);
        }
    }
}
