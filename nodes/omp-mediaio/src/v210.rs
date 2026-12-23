//! Direkte Umwandlung zwischen `v210` (MXL-Grain, 4:2:2, 10 Bit) und den 8-Bit-Formaten, in denen die Mischer rechnen.
//!
//! Ein Durchgang vom gemeinsamen Speicher in den Zielpuffer (und zurück) ersetzt die Kette Kopie → `v210→Y42B` →
//! `Y42B→AYUV`. Das Ergebnis ist **bitgleich** mit den `videoconvert`-Stufen dieser Kette (Test
//! `gleiches_ergebnis_wie_videoconvert`): 10 → 8 Bit schneidet ab, Farbe wird waagerecht verdoppelt; zurück wird sie je
//! Pixelpaar aufgerundet gemittelt. Auf x86-64 mit SSSE3 (zur Laufzeit geprüft), sonst dieselbe Rechnung ohne SIMD.
//!
//! Block: 6 Pixel in 16 Byte — vier 32-Bit-Worte zu drei 10-Bit-Werten: `U0 Y0 V0 | Y1 U1 Y2 | V1 Y3 U2 | Y4 V2 Y5`.

/// Zeilenlänge eines v210-Bildes in Byte (auf 48 Pixel = 128 Byte aufgerundet).
pub fn stride(width: usize) -> usize {
    width.div_ceil(48) * 128
}

pub fn frame_size(width: usize, height: usize) -> usize {
    stride(width) * height
}

/// Lage der drei Ebenen eines Y42B-Bildes wie bei GStreamer (`GstVideoInfo`): (Y-Zeile, Farb-Zeile, Bildgröße in Byte).
pub fn y42b_layout(width: usize, height: usize) -> (usize, usize, usize) {
    let (ys, cs) = (width.next_multiple_of(4), width.next_multiple_of(8) / 2);
    (ys, cs, (ys + 2 * cs) * height)
}

#[inline(always)]
fn load(src: &[u8], word: usize) -> u32 {
    u32::from_le_bytes([src[word * 4], src[word * 4 + 1], src[word * 4 + 2], src[word * 4 + 3]])
}

/// Ein Block als 8-Bit-Werte: `U0 Y0 V0 . Y1 U1 Y2 . V1 Y3 U2 . Y4 V2 Y5 .`
#[inline(always)]
fn block_to_8bit(src: &[u8]) -> [u8; 16] {
    let mut out = [0u8; 16];
    for (i, o) in out.chunks_exact_mut(4).enumerate() {
        let w = load(src, i);
        o.copy_from_slice(&((w >> 2 & 0xff) | (w >> 4 & 0xff00) | (w >> 6 & 0xff_0000)).to_le_bytes());
    }
    out
}

/// Lage der sechs Pixel (A Y U V) in `block_to_8bit`; 0x80 = Null (Alpha wird danach auf 255 gesetzt).
const AYUV_SHUFFLE: [u8; 24] = [
    0x80, 1, 0, 2, 0x80, 4, 0, 2, 0x80, 6, 5, 8, 0x80, 9, 5, 8, 0x80, 12, 10, 13, 0x80, 14, 10, 13,
];
/// Y0…Y5, U0…U2, V0…V2 in `block_to_8bit`.
const PLANAR_SHUFFLE: [u8; 16] = [1, 4, 6, 9, 12, 14, 0x80, 0x80, 0, 5, 10, 0x80, 2, 8, 13, 0x80];

#[inline(always)]
fn block_to_ayuv(src: &[u8], dst: &mut [u8]) {
    let b = block_to_8bit(src);
    for (d, &s) in dst.iter_mut().zip(&AYUV_SHUFFLE) {
        *d = if s == 0x80 { 255 } else { b[s as usize & 15] };
    }
}

/// `src`: v210-Bild, `dst`: AYUV (`width * 4` Byte je Zeile), Alpha 255. Zu kurze Puffer: es werden nur ganze Zeilen
/// umgewandelt, die in beide passen.
pub fn to_ayuv(src: &[u8], dst: &mut [u8], width: usize) {
    for (s, d) in src.chunks_exact(stride(width)).zip(dst.chunks_exact_mut(width * 4)) {
        #[allow(unused_mut)]
        let mut done = 0;
        #[cfg(target_arch = "x86_64")]
        if std::arch::is_x86_feature_detected!("ssse3") {
            // SAFETY: SSSE3 ist vorhanden; die Funktion bleibt innerhalb der übergebenen Zeilen.
            done = unsafe { x86::row_to_ayuv(s, d) };
        }
        let (s, d) = (&s[done * 16..], &mut d[done * 24..]);
        let mut out = d.chunks_exact_mut(24);
        let mut blocks = s.chunks_exact(16);
        for (o, b) in out.by_ref().zip(blocks.by_ref()) {
            block_to_ayuv(b, o);
        }
        let rest = out.into_remainder();
        if !rest.is_empty() {
            let mut tmp = [0u8; 24];
            let at = d_len_blocks(width, done) * 16;
            block_to_ayuv(&s[at..at + 16], &mut tmp);
            rest.copy_from_slice(&tmp[..rest.len()]);
        }
    }
}

/// Ganze Blöcke einer Zeile nach den ersten `done`.
fn d_len_blocks(width: usize, done: usize) -> usize {
    width / 6 - done
}

/// `src`: v210-Bild, `dst`: Y42B in der Aufteilung von [`y42b_layout`].
pub fn to_y42b(src: &[u8], dst: &mut [u8], width: usize, height: usize) {
    let (ys, cs, size) = y42b_layout(width, height);
    if dst.len() < size || src.len() < frame_size(width, height) {
        return;
    }
    let (y, c) = dst[..size].split_at_mut(ys * height);
    let (u, v) = c.split_at_mut(cs * height);
    let planes = y.chunks_exact_mut(ys).zip(u.chunks_exact_mut(cs)).zip(v.chunks_exact_mut(cs));
    for (s, ((y, u), v)) in src.chunks_exact(stride(width)).zip(planes) {
        #[allow(unused_mut)]
        let mut done = 0;
        #[cfg(target_arch = "x86_64")]
        if std::arch::is_x86_feature_detected!("ssse3") {
            // SAFETY: wie oben.
            done = unsafe { x86::row_to_y42b(s, y, u, v) };
        }
        for i in done..width.div_ceil(6) {
            let b = block_to_8bit(&s[i * 16..i * 16 + 16]);
            for (k, o) in y[i * 6..].iter_mut().take(6).enumerate() {
                *o = b[PLANAR_SHUFFLE[k] as usize];
            }
            for (k, o) in u[i * 3..].iter_mut().take(3).enumerate() {
                *o = b[PLANAR_SHUFFLE[8 + k] as usize];
            }
            for (k, o) in v[i * 3..].iter_mut().take(3).enumerate() {
                *o = b[PLANAR_SHUFFLE[12 + k] as usize];
            }
        }
    }
}

/// `src`: v210-Bild, `dst`: GRAY8 (Zeile auf 4 Byte aufgerundet), Helligkeit 16…235 auf 0…255 aufgeweitet.
pub fn to_key_gray8(src: &[u8], dst: &mut [u8], width: usize) {
    for (s, d) in src.chunks_exact(stride(width)).zip(dst.chunks_exact_mut(width.next_multiple_of(4))) {
        #[allow(unused_mut)]
        let mut done = 0;
        #[cfg(target_arch = "x86_64")]
        if std::arch::is_x86_feature_detected!("ssse3") {
            // SAFETY: wie oben.
            done = unsafe { x86::row_to_key(s, d) };
        }
        for (b, o) in s[done * 16..].chunks_exact(16).zip(d[done * 6..width].chunks_mut(6)) {
            let w = [load(b, 0), load(b, 1), load(b, 2), load(b, 3)];
            let y = [w[0] >> 10, w[1], w[1] >> 20, w[2] >> 10, w[3], w[3] >> 20];
            for (o, y) in o.iter_mut().zip(y) {
                // 10 Bit: 64…940 → 0…255, gerundet (×19077 ≈ ×255/876 in 16 Nachkommastellen)
                *o = (((y & 0x3ff).saturating_sub(64) * 19077 + 32768) >> 16).min(255) as u8;
            }
        }
    }
}

#[inline(always)]
fn block_from_ayuv(p: &[u8], dst: &mut [u8]) {
    let y = |i: usize| (p[i * 4 + 1] as u32) << 2;
    let c = |i: usize, k: usize| (p[i * 8 + k] as u32 + p[i * 8 + 4 + k] as u32).div_ceil(2) << 2;
    let words = [
        c(0, 2) | y(0) << 10 | c(0, 3) << 20,
        y(1) | c(1, 2) << 10 | y(2) << 20,
        c(1, 3) | y(3) << 10 | c(2, 2) << 20,
        y(4) | c(2, 3) << 10 | y(5) << 20,
    ];
    for (o, w) in dst.chunks_exact_mut(4).zip(words) {
        o.copy_from_slice(&w.to_le_bytes());
    }
}

/// Setzt den Alphakanal eines AYUV-Bilds aus einer GRAY8-Ebene (Zeilenlänge auf 4 aufgerundet). Passt deren Größe nicht zum
/// Bild, wird alles durchsichtig.
pub fn set_alpha(ayuv: &mut [u8], alpha: &[u8], width: usize) {
    let fits = width > 0 && alpha.len() * width * 4 == ayuv.len() * width.next_multiple_of(4);
    if !fits {
        ayuv.chunks_exact_mut(4).for_each(|p| p[0] = 0);
        return;
    }
    for (row, a) in ayuv.chunks_exact_mut(width * 4).zip(alpha.chunks_exact(width.next_multiple_of(4))) {
        #[allow(unused_mut)]
        let mut done = 0;
        #[cfg(target_arch = "x86_64")]
        {
            // SAFETY: SSE2 gehört zu x86_64; die Funktion bleibt innerhalb der übergebenen Zeilen.
            done = unsafe { x86::row_set_alpha(row, a) };
        }
        row[done * 4..].chunks_exact_mut(4).zip(&a[done..]).for_each(|(p, a)| p[0] = *a);
    }
}

/// `src`: AYUV (`width * 4` Byte je Zeile), `dst`: v210-Bild; Alpha entfällt, der Zeilenrest wird genullt.
pub fn from_ayuv(src: &[u8], dst: &mut [u8], width: usize) {
    for (s, d) in src.chunks_exact(width * 4).zip(dst.chunks_exact_mut(stride(width))) {
        #[allow(unused_mut)]
        let mut done = 0;
        #[cfg(target_arch = "x86_64")]
        if std::arch::is_x86_feature_detected!("ssse3") {
            // SAFETY: wie oben.
            done = unsafe { x86::row_from_ayuv(s, d) };
        }
        let mut pixels = s[done * 24..].chunks_exact(24);
        let mut at = done * 16;
        for p in pixels.by_ref() {
            block_from_ayuv(p, &mut d[at..at + 16]);
            at += 16;
        }
        let rest = pixels.remainder();
        if !rest.is_empty() {
            // Auffüllen mit Schwarz (Y 0 in 8 Bit wie der Zeilenrest); Farbe des letzten Pixels, falls die Breite ungerade ist.
            let mut tmp = [0u8; 24];
            tmp[..rest.len()].copy_from_slice(rest);
            if rest.len() % 8 == 4 {
                tmp.copy_within(rest.len() - 4..rest.len(), rest.len());
            }
            block_from_ayuv(&tmp, &mut d[at..at + 16]);
            at += 16;
        }
        d[at..].fill(0);
    }
}

#[cfg(target_arch = "x86_64")]
mod x86 {
    use super::{AYUV_SHUFFLE, PLANAR_SHUFFLE};
    use std::arch::x86_64::*;

    #[inline]
    #[target_feature(enable = "ssse3")]
    unsafe fn load_8bit(p: *const u8) -> __m128i {
        unsafe {
            let w = _mm_loadu_si128(p.cast());
            let a = _mm_and_si128(_mm_srli_epi32(w, 2), _mm_set1_epi32(0xff));
            let b = _mm_and_si128(_mm_srli_epi32(w, 4), _mm_set1_epi32(0xff00));
            let c = _mm_and_si128(_mm_srli_epi32(w, 6), _mm_set1_epi32(0xff_0000));
            _mm_or_si128(_mm_or_si128(a, b), c)
        }
    }

    /// Rückgabe jeweils: Zahl der umgewandelten Blöcke (der Rest der Zeile bleibt der skalaren Fassung).
    #[target_feature(enable = "ssse3")]
    pub unsafe fn row_to_ayuv(src: &[u8], dst: &mut [u8]) -> usize {
        let n = (src.len() / 16).min(dst.len() / 24);
        unsafe {
            let lo = _mm_loadu_si128(AYUV_SHUFFLE.as_ptr().cast());
            let hi = _mm_loadl_epi64(AYUV_SHUFFLE.as_ptr().add(16).cast());
            let alpha = _mm_set1_epi32(0xff);
            for i in 0..n {
                let v = load_8bit(src.as_ptr().add(i * 16));
                let d = dst.as_mut_ptr().add(i * 24);
                _mm_storeu_si128(d.cast(), _mm_or_si128(_mm_shuffle_epi8(v, lo), alpha));
                _mm_storel_epi64(d.add(16).cast(), _mm_or_si128(_mm_shuffle_epi8(v, hi), alpha));
            }
        }
        n
    }

    #[target_feature(enable = "ssse3")]
    pub unsafe fn row_to_y42b(src: &[u8], y: &mut [u8], u: &mut [u8], v: &mut [u8]) -> usize {
        // Geschrieben werden 8 bzw. 4 Byte je Block (6 bzw. 3 gültige): der letzte Block bleibt übrig.
        let n = (src.len() / 16).min(y.len().saturating_sub(2) / 6).min(u.len().min(v.len()).saturating_sub(1) / 3);
        unsafe {
            let shuffle = _mm_loadu_si128(PLANAR_SHUFFLE.as_ptr().cast());
            for i in 0..n {
                let b = _mm_shuffle_epi8(load_8bit(src.as_ptr().add(i * 16)), shuffle);
                _mm_storel_epi64(y.as_mut_ptr().add(i * 6).cast(), b);
                let chroma = _mm_cvtsi128_si64(_mm_unpackhi_epi64(b, b)) as u64;
                u.as_mut_ptr().add(i * 3).cast::<u32>().write_unaligned(chroma as u32);
                v.as_mut_ptr().add(i * 3).cast::<u32>().write_unaligned((chroma >> 32) as u32);
            }
        }
        n
    }

    #[target_feature(enable = "ssse3")]
    pub unsafe fn row_to_key(src: &[u8], dst: &mut [u8]) -> usize {
        // Geschrieben werden 8 Byte je Block (6 gültige): der letzte Block bleibt übrig.
        let n = (src.len() / 16).min(dst.len().saturating_sub(2) / 6);
        unsafe {
            let ten = _mm_set1_epi32(0x3ff);
            let first = _mm_setr_epi32(-1, 0, -1, 0);
            let two = _mm_set1_epi16(2);
            // je Wertepaar (y, 2): y × 19077 + 2 × 16384 — dieselbe Rundung wie skalar
            let scale = _mm_set1_epi32(16384 << 16 | 19077);
            let order = _mm_setr_epi8(0, 2, 3, 4, 6, 7, -128, -128, -128, -128, -128, -128, -128, -128, -128, -128);
            for i in 0..n {
                let w = _mm_loadu_si128(src.as_ptr().add(i * 16).cast());
                // Worte 0 und 2: Y in der Mitte; Worte 1 und 3: Y unten und oben
                let mid = _mm_and_si128(_mm_srli_epi32(w, 10), ten);
                let outer = _mm_or_si128(_mm_and_si128(w, ten), _mm_slli_epi32(_mm_and_si128(_mm_srli_epi32(w, 20), ten), 16));
                let y = _mm_or_si128(_mm_and_si128(first, mid), _mm_andnot_si128(first, outer));
                let y = _mm_subs_epu16(y, _mm_set1_epi16(64));
                let lo = _mm_srli_epi32(_mm_madd_epi16(_mm_unpacklo_epi16(y, two), scale), 16);
                let hi = _mm_srli_epi32(_mm_madd_epi16(_mm_unpackhi_epi16(y, two), scale), 16);
                let v = _mm_packs_epi32(lo, hi);
                _mm_storel_epi64(dst.as_mut_ptr().add(i * 6).cast(), _mm_shuffle_epi8(_mm_packus_epi16(v, v), order));
            }
        }
        n
    }

    /// Rückgabe: Zahl der bearbeiteten Bildpunkte.
    #[target_feature(enable = "sse2")]
    pub unsafe fn row_set_alpha(row: &mut [u8], alpha: &[u8]) -> usize {
        let n = (row.len() / 64).min(alpha.len() / 16);
        unsafe {
            let zero = _mm_setzero_si128();
            let keep = _mm_set1_epi32(!0xff);
            for i in 0..n {
                let a = _mm_loadu_si128(alpha.as_ptr().add(i * 16).cast());
                let (lo, hi) = (_mm_unpacklo_epi8(a, zero), _mm_unpackhi_epi8(a, zero));
                let wide = [_mm_unpacklo_epi16(lo, zero), _mm_unpackhi_epi16(lo, zero), _mm_unpacklo_epi16(hi, zero), _mm_unpackhi_epi16(hi, zero)];
                for (k, a) in wide.into_iter().enumerate() {
                    let p = row.as_mut_ptr().add(i * 64 + k * 16).cast::<__m128i>();
                    _mm_storeu_si128(p, _mm_or_si128(_mm_and_si128(_mm_loadu_si128(p), keep), a));
                }
            }
        }
        n * 16
    }

    #[target_feature(enable = "ssse3")]
    pub unsafe fn row_from_ayuv(src: &[u8], dst: &mut [u8]) -> usize {
        let n = (src.len() / 24).min(dst.len() / 16);
        const Z: i8 = -128;
        unsafe {
            // a = Pixel 0–3, b = Pixel 2–5; einmal mit der Farbe der geraden, einmal der ungeraden Pixel. Der Mittelwert
            // lässt Y (in beiden gleich) unverändert und rundet die Farbe auf.
            let even_a = _mm_setr_epi8(2, 1, 3, Z, 5, 10, 9, Z, 11, 13, Z, Z, Z, Z, Z, Z);
            let even_b = _mm_setr_epi8(Z, Z, Z, Z, Z, Z, Z, Z, Z, Z, 10, Z, 9, 11, 13, Z);
            let odd_a = _mm_setr_epi8(6, 1, 7, Z, 5, 14, 9, Z, 15, 13, Z, Z, Z, Z, Z, Z);
            let odd_b = _mm_setr_epi8(Z, Z, Z, Z, Z, Z, Z, Z, Z, Z, 14, Z, 9, 15, 13, Z);
            for i in 0..n {
                let s = src.as_ptr().add(i * 24);
                let a = _mm_loadu_si128(s.cast());
                let b = _mm_loadu_si128(s.add(8).cast());
                let even = _mm_or_si128(_mm_shuffle_epi8(a, even_a), _mm_shuffle_epi8(b, even_b));
                let odd = _mm_or_si128(_mm_shuffle_epi8(a, odd_a), _mm_shuffle_epi8(b, odd_b));
                let v = _mm_avg_epu8(even, odd);
                let w0 = _mm_slli_epi32(_mm_and_si128(v, _mm_set1_epi32(0xff)), 2);
                let w1 = _mm_slli_epi32(_mm_and_si128(v, _mm_set1_epi32(0xff00)), 4);
                let w2 = _mm_slli_epi32(_mm_and_si128(v, _mm_set1_epi32(0xff_0000)), 6);
                _mm_storeu_si128(dst.as_mut_ptr().add(i * 16).cast(), _mm_or_si128(_mm_or_si128(w0, w1), w2));
            }
        }
        n
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Reproduzierbares Rauschen, für v210 auf gültige Worte (obere zwei Bit 0) begrenzt.
    fn noise(len: usize, v210: bool) -> Vec<u8> {
        let mut x = 0x2545_f491u32;
        let mut out = Vec::with_capacity(len + 4);
        while out.len() < len {
            x ^= x << 13;
            x ^= x >> 17;
            x ^= x << 5;
            out.extend_from_slice(&(if v210 { x & 0x3fff_ffff } else { x }).to_le_bytes());
        }
        out.truncate(len);
        out
    }

    #[test]
    fn simd_gleich_skalar() {
        for width in [2usize, 6, 46, 48, 320, 640, 720, 1280, 1366, 1920] {
            let v = noise(frame_size(width, 2), true);
            let mut fast = vec![0u8; width * 4 * 2];
            to_ayuv(&v, &mut fast, width);
            for (s, d) in v.chunks_exact(stride(width)).zip(fast.chunks_exact(width * 4)) {
                for (x, px) in d.chunks_exact(4).enumerate() {
                    let mut want = [0u8; 24];
                    block_to_ayuv(&s[x / 6 * 16..x / 6 * 16 + 16], &mut want);
                    assert_eq!(px, &want[x % 6 * 4..x % 6 * 4 + 4], "Breite {width}, Pixel {x}");
                }
            }
            // Zurück: die Farbe ist je Pixelpaar gleich, der Weg AYUV → v210 → AYUV ist deshalb verlustfrei.
            let mut back = vec![0xaau8; frame_size(width, 2)];
            from_ayuv(&fast, &mut back, width);
            let mut again = vec![0u8; fast.len()];
            to_ayuv(&back, &mut again, width);
            assert!(again == fast, "Breite {width}");
        }
    }

    #[test]
    fn zu_kurze_puffer_werden_nicht_ueberschritten() {
        let mut dst = vec![7u8; 1280 * 4];
        to_ayuv(&[0u8; 100], &mut dst, 1280);
        to_y42b(&[0u8; 100], &mut dst, 1280, 720);
        from_ayuv(&[0u8; 100], &mut dst, 1280);
        assert!(dst.iter().all(|&b| b == 7));
    }

    #[test]
    fn key_und_alpha_simd_gleich_skalar() {
        for width in [2usize, 6, 46, 320, 1280, 1366, 1920] {
            let v = noise(frame_size(width, 2), true);
            let line = width.next_multiple_of(4);
            let mut key = vec![9u8; line * 2];
            to_key_gray8(&v, &mut key, width);
            for (row, k) in v.chunks_exact(stride(width)).zip(key.chunks_exact(line)) {
                for (x, &got) in k[..width].iter().enumerate() {
                    let w = [load(row, x / 6 * 4), load(row, x / 6 * 4 + 1), load(row, x / 6 * 4 + 2), load(row, x / 6 * 4 + 3)];
                    let y = [w[0] >> 10, w[1], w[1] >> 20, w[2] >> 10, w[3], w[3] >> 20][x % 6] & 0x3ff;
                    let want = (((y.max(64) - 64) * 19077 + 32768) >> 16).min(255);
                    assert_eq!(got as u32, want, "Breite {width}, Pixel {x}");
                }
            }
            let before = noise(width * 4 * 2, false);
            let mut image = before.clone();
            set_alpha(&mut image, &key, width);
            for (i, (p, b)) in image.chunks_exact(4).zip(before.chunks_exact(4)).enumerate() {
                assert_eq!((p[0], &p[1..]), (key[i / width * line + i % width], &b[1..]), "Breite {width}, Pixel {i}");
            }
        }
    }

    #[test]
    fn key_wird_auf_vollen_bereich_aufgeweitet() {
        let width = 48;
        for (y, want) in [(0u32, 0u8), (64, 0), (503, 128), (940, 255), (1023, 255)] {
            let block: Vec<u8> = [y << 10, y | y << 20, y << 10, y | y << 20].iter().flat_map(|w| w.to_le_bytes()).collect();
            let src = block.repeat(8);
            let mut out = vec![1u8; width];
            to_key_gray8(&src, &mut out, width);
            assert!(out.iter().all(|&v| v == want), "{y}: {out:?}");
        }
    }

    #[cfg(any(feature = "mxl", feature = "preview"))]
    fn convert(src: Vec<u8>, from: &str, to: &str, w: usize, h: usize) -> Vec<u8> {
        use gstreamer as gst;
        use gstreamer::prelude::*;
        gst::init().unwrap();
        let size = src.len();
        let p = gst::parse::launch(&format!(
            "appsrc name=s format=time caps=video/x-raw,format={from},width={w},height={h},framerate=25/1 ! videoconvert ! \
             video/x-raw,format=Y42B ! videoconvert ! video/x-raw,format={to} ! appsink name=o sync=false"
        ))
        .unwrap()
        .downcast::<gst::Pipeline>()
        .unwrap();
        let s = p.by_name("s").unwrap().downcast::<gstreamer_app::AppSrc>().unwrap();
        let o = p.by_name("o").unwrap().downcast::<gstreamer_app::AppSink>().unwrap();
        p.set_state(gst::State::Playing).unwrap();
        assert_eq!(size, src.len());
        s.push_buffer(gst::Buffer::from_slice(src)).unwrap();
        let out = o.try_pull_sample(gst::ClockTime::from_seconds(5)).expect("Bild").buffer().unwrap().map_readable().unwrap().to_vec();
        p.set_state(gst::State::Null).unwrap();
        out
    }

    #[cfg(any(feature = "mxl", feature = "preview"))]
    #[test]
    fn gleiches_ergebnis_wie_videoconvert() {
        for (w, h) in [(640usize, 480usize), (1280, 720), (1920, 1080), (1366, 768)] {
            let src = noise(frame_size(w, h), true);
            let mut ayuv = vec![0u8; w * h * 4];
            to_ayuv(&src, &mut ayuv, w);
            assert!(convert(src.clone(), "v210", "AYUV", w, h) == ayuv, "v210→AYUV {w}x{h}");

            let mut planar = vec![0u8; y42b_layout(w, h).2];
            to_y42b(&src, &mut planar, w, h);
            let want = convert(src, "v210", "Y42B", w, h);
            assert_eq!(want.len(), planar.len());
            let (ys, _, _) = y42b_layout(w, h);
            for row in 0..h {
                assert!(want[row * ys..row * ys + w] == planar[row * ys..row * ys + w], "v210→Y42B {w}x{h}, Zeile {row}");
            }
            if w % 8 == 0 {
                assert!(want == planar, "v210→Y42B {w}x{h}");
            }

            let src = noise(w * h * 4, false);
            let mut out = vec![0u8; frame_size(w, h)];
            from_ayuv(&src, &mut out, w);
            let want = convert(src, "AYUV", "v210", w, h);
            for (row, (a, b)) in want.chunks_exact(stride(w)).zip(out.chunks_exact(stride(w))).enumerate() {
                let bytes = w / 6 * 16;
                assert!(a[..bytes] == b[..bytes], "AYUV→v210 {w}x{h}, Zeile {row}");
            }
        }
    }

    /// Zeit je Bild (nur Ausgabe): `cargo test --release -p omp-mediaio v210 -- --ignored --nocapture`
    #[test]
    #[ignore = "Messung"]
    fn zeit_je_bild() {
        for (w, h) in [(1280usize, 720usize), (1920, 1080)] {
            let src = noise(frame_size(w, h), true);
            let (mut a, mut p, mut b) = (vec![0u8; w * h * 4], vec![0u8; y42b_layout(w, h).2], vec![0u8; frame_size(w, h)]);
            let time = |f: &mut dyn FnMut()| {
                let t = std::time::Instant::now();
                (0..50).for_each(|_| f());
                t.elapsed().as_secs_f64() * 1000.0 / 50.0
            };
            let t1 = time(&mut || to_ayuv(std::hint::black_box(&src), &mut a, w));
            let t2 = time(&mut || to_y42b(std::hint::black_box(&src), &mut p, w, h));
            let t3 = time(&mut || from_ayuv(std::hint::black_box(&a), &mut b, w));
            let mut k = vec![0u8; w * h];
            let t4 = time(&mut || to_key_gray8(std::hint::black_box(&src), &mut k, w));
            let t5 = time(&mut || set_alpha(&mut a, std::hint::black_box(&k), w));
            println!("{w}x{h}: v210→AYUV {t1:.2} ms, v210→Y42B {t2:.2} ms, AYUV→v210 {t3:.2} ms, Key {t4:.2} ms, Alpha {t5:.2} ms");
        }
    }
}
