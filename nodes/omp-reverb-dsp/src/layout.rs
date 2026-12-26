//! Kanal-Layouts und die Wege der Matrix (§4). Bis 5.1; Reihenfolge nach ITU-R BS.2051-3
//! System B: `L R C LFE Ls Rs`.

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum Layout {
    #[serde(rename = "mono")]
    Mono,
    #[serde(rename = "stereo")]
    Stereo,
    #[serde(rename = "5.1")]
    Surround51,
}

/// Index des LFE in 5.1; er wird nie verhallt.
pub const LFE: usize = 3;

impl Layout {
    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "mono" => Some(Self::Mono),
            "stereo" => Some(Self::Stereo),
            "5.1" => Some(Self::Surround51),
            _ => None,
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            Self::Mono => "mono",
            Self::Stereo => "stereo",
            Self::Surround51 => "5.1",
        }
    }

    pub fn channels(self) -> usize {
        match self {
            Self::Mono => 1,
            Self::Stereo => 2,
            Self::Surround51 => 6,
        }
    }

    /// Kanäle, die verhallt werden (ohne LFE).
    pub fn reverb_channels(self) -> &'static [usize] {
        match self {
            Self::Mono => &[0],
            Self::Stereo => &[0, 1],
            Self::Surround51 => &[0, 1, 2, 4, 5],
        }
    }
}

/// Ein Weg: Eingangskanal → Ausgangskanal mit Kanal `ir_channel` der Impulsantwort.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Route {
    pub input: usize,
    pub output: usize,
    pub ir_channel: usize,
}

fn route(input: usize, output: usize, ir_channel: usize) -> Route {
    Route { input, output, ir_channel }
}

/// Zuordnung nach der Tabelle in §4 aus der Kanalzahl der IR. Ein 5.1-Eingang in einen
/// Nicht-5.1-Ausgang (und umgekehrt mehr als 2 → 5.1) ist außer diagonal nicht vorgesehen.
pub fn routes(ir_channels: usize, input: Layout, output: Layout) -> Result<Vec<Route>, String> {
    let ins = input.reverb_channels();
    let outs = output.reverb_channels();
    let n = outs.len();
    // Eine IR mit LFE-Spur (6 Kanäle für 5.1): LFE überspringen.
    let pick = |ch: usize| if ir_channels == output.channels() && output == Layout::Surround51 { outs[ch] } else { ch };
    let multi = ir_channels == n || (output == Layout::Surround51 && ir_channels == 6);
    use Layout::*;
    let routes = match (input, output) {
        (Mono, Mono) if ir_channels == 1 => vec![route(0, 0, 0)],
        (Mono, _) if multi => (0..n).map(|c| route(0, outs[c], pick(c))).collect(),
        (Stereo, Stereo) if ir_channels == 4 => vec![route(0, 0, 0), route(0, 1, 1), route(1, 0, 2), route(1, 1, 3)],
        (Stereo, Stereo) if ir_channels == 1 || ir_channels == 2 => vec![route(0, 0, 0), route(1, 1, ir_channels - 1)],
        // Stereo → Mono/5.1: je Eingang ein vollständiger Satz, oder ein gemeinsamer.
        (Stereo, _) if ir_channels == 2 * n => ins.iter().flat_map(|&i| (0..n).map(move |c| route(i, outs[c], i * n + c))).collect(),
        (Stereo, _) if multi => ins.iter().flat_map(|&i| (0..n).map(|c| route(i, outs[c], pick(c))).collect::<Vec<_>>()).collect(),
        (Surround51, Surround51) if ir_channels == 1 => ins.iter().map(|&i| route(i, i, 0)).collect(),
        (Surround51, Surround51) if ir_channels == 5 => ins.iter().enumerate().map(|(c, &i)| route(i, i, c)).collect(),
        (Surround51, Surround51) if ir_channels == 6 => ins.iter().map(|&i| route(i, i, i)).collect(),
        _ => return Err(format!("Impulsantwort mit {ir_channels} Kanälen passt nicht zu {} → {}", input.name(), output.name())),
    };
    Ok(routes)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn table() {
        use Layout::*;
        assert_eq!(routes(1, Mono, Mono).unwrap().len(), 1);
        assert_eq!(routes(2, Mono, Stereo).unwrap().len(), 2);
        assert_eq!(routes(4, Stereo, Stereo).unwrap().len(), 4);
        assert_eq!(routes(2, Stereo, Stereo).unwrap(), vec![route(0, 0, 0), route(1, 1, 1)]);
        assert_eq!(routes(10, Stereo, Surround51).unwrap().len(), 10);
        let six = routes(6, Mono, Surround51).unwrap();
        assert_eq!(six.len(), 5);
        assert!(six.iter().all(|r| r.output != LFE && r.ir_channel == r.output));
        let five = routes(5, Mono, Surround51).unwrap();
        assert_eq!(five.iter().map(|r| r.output).collect::<Vec<_>>(), vec![0, 1, 2, 4, 5]);
        assert!(routes(5, Surround51, Surround51).unwrap().iter().all(|r| r.input == r.output && r.input != LFE));
        assert!(routes(3, Stereo, Stereo).is_err());
        assert!(routes(2, Surround51, Stereo).is_err());
    }
}
