//! Kürzt einen Audio-Eingangspuffer, in dem dauerhaft ein Rest liegen bleibt (Folge eines Bursts): Der Rest ist reine
//! Latenz. Gilt für Mikrofone (`peer.rs`) und Programmeingänge (`mxl_io.rs`).

use std::collections::VecDeque;

/// Takte je Beobachtungsfenster (0,5 s).
const WINDOW: u32 = crate::mix::ticks(500);
/// Mehr als ~3 ms Rest über das ganze Fenster ist ungenutzt.
const LIMIT: usize = 160;
const KEEP: usize = 80;

pub struct Trim {
    ticks: u32,
    min_rest: usize,
}

impl Default for Trim {
    fn default() -> Self {
        Self { ticks: 0, min_rest: usize::MAX }
    }
}

impl Trim {
    /// Nach jedem Abholen aufrufen; liefert die Zahl der verworfenen (ältesten) Samples.
    pub fn after_pull(&mut self, q: &mut VecDeque<f32>) -> usize {
        self.min_rest = self.min_rest.min(q.len());
        self.ticks += 1;
        if self.ticks < WINDOW {
            return 0;
        }
        let cut = if self.min_rest > LIMIT { self.min_rest - KEEP } else { 0 };
        q.drain(..cut);
        *self = Self::default();
        cut
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn run(rest: usize, jitter: bool) -> usize {
        let mut t = Trim::default();
        let mut q: VecDeque<f32> = std::iter::repeat_n(0.0, rest).collect();
        for i in 0..WINDOW {
            if jitter && i == 7 {
                q.truncate(0); // einmal leer: der Rest wird gebraucht
                q.extend(std::iter::repeat_n(0.0, rest));
                t.min_rest = 0;
            }
            t.after_pull(&mut q);
        }
        q.len()
    }

    #[test]
    fn dauerhafter_rest_wird_gekuerzt_kleiner_und_schwankender_bleibt() {
        assert_eq!(run(4800, false), KEEP);
        assert_eq!(run(LIMIT, false), LIMIT);
        assert_eq!(run(4800, true), 4800);
    }
}
