//! Ein Bild in waagrechte Streifen teilen und je Streifen auf einem eigenen Thread rechnen.

/// Streifen beginnen auf einem Vielfachen davon: die Wandaufnahme hat je so viele Zeilen dieselben Werte.
pub const ALIGN: usize = 8;

/// Höchstzahl ohne ausdrückliche Vorgabe; der Rechner gehört auch anderen Nodes.
const AUTO_MAX: usize = 4;

/// Zeilen je Streifen, wenn `h` Zeilen auf `n` Threads verteilt werden.
pub fn height(h: usize, n: usize) -> usize {
    h.div_ceil(n.max(1)).next_multiple_of(ALIGN)
}

/// Threadzahlen (Chroma-Key, Personenerkennung) aus `OMP_STUDIO_THREADS`. Leer, 0 oder ungültig = automatisch: Chroma-Key auf der
/// Hälfte der Kerne (höchstens 4), mit Personenerkennung auf einem — dort bremsten weitere Threads das Netz (gemessen).
pub fn threads(setting: Option<&str>, cores: usize) -> (usize, usize) {
    match setting.and_then(|s| s.trim().parse::<usize>().ok()) {
        Some(n) if n > 0 => (n.min(64), n.min(64)),
        _ => ((cores / 2).clamp(1, AUTO_MAX), 1),
    }
}

/// Ruft `f(Nummer, Teil)` für jeden Teil auf, den ersten im laufenden Thread; kehrt zurück, wenn alle fertig sind.
pub fn run<T: Send>(parts: impl Iterator<Item = T>, f: impl Fn(usize, T) + Sync) {
    let f = &f;
    std::thread::scope(|s| {
        let mut parts = parts.enumerate();
        let first = parts.next();
        for (i, part) in parts {
            s.spawn(move || f(i, part));
        }
        if let Some((i, part)) = first {
            f(i, part);
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn streifen_und_threadzahl() {
        assert_eq!(height(1080, 1), 1080);
        assert_eq!(height(1080, 4), 272);
        assert_eq!(height(480, 7), 72);
        assert_eq!(threads(None, 1), (1, 1));
        assert_eq!(threads(None, 8), (4, 1));
        assert_eq!(threads(Some(""), 6), (3, 1));
        assert_eq!(threads(Some("0"), 32), (4, 1));
        assert_eq!(threads(Some("12"), 4), (12, 12));
    }
}
