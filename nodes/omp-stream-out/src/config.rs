//! Einstellungen des Streaming-Ausgangs und ihre Prüfung; Auslieferung der HLS-/DASH-Dateien (reine Logik).

use serde_json::{Value, json};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Mode {
    Rtmp,
    Hls,
    Dash,
}

impl Mode {
    pub fn parse(s: &str) -> Result<Mode, String> {
        match s {
            "rtmp" => Ok(Mode::Rtmp),
            "hls" => Ok(Mode::Hls),
            "dash" => Ok(Mode::Dash),
            other => Err(format!("Art „{other}“ unbekannt (rtmp, hls, dash)")),
        }
    }
    pub fn as_str(self) -> &'static str {
        match self {
            Mode::Rtmp => "rtmp",
            Mode::Hls => "hls",
            Mode::Dash => "dash",
        }
    }
    /// Pfad der Wiedergabeliste am Node (leer bei RTMP).
    pub fn playlist(self) -> &'static str {
        match self {
            Mode::Rtmp => "",
            Mode::Hls => "/hls/index.m3u8",
            Mode::Dash => "/dash/manifest.mpd",
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct Settings {
    pub mode: Mode,
    /// RTMP-Ziel ohne Stream-Key (`rtmp://host/app` oder `rtmps://…`)
    pub url: String,
    pub video_kbps: u32,
    pub audio_kbps: u32,
    /// Ausgabehöhe in Pixeln; 0 = wie die Quelle
    pub height: u32,
    pub segment_seconds: u32,
    pub enabled: bool,
}

impl Default for Settings {
    fn default() -> Self {
        Settings { mode: Mode::Hls, url: String::new(), video_kbps: 4000, audio_kbps: 128, height: 0, segment_seconds: 4, enabled: false }
    }
}

pub fn validate_url(u: &str) -> Result<String, String> {
    let u = u.trim().trim_end_matches('/');
    if u.is_empty() {
        return Ok(String::new());
    }
    let rest = u.strip_prefix("rtmp://").or_else(|| u.strip_prefix("rtmps://")).ok_or("Ziel muss mit rtmp:// oder rtmps:// beginnen")?;
    if rest.is_empty() || u.chars().any(|c| c.is_whitespace() || c.is_control()) {
        return Err("Ziel ist keine gültige Adresse".into());
    }
    if rest.split('/').next().is_some_and(|h| h.contains('@')) {
        return Err("Zugangsdaten nicht in die Adresse schreiben (Stream-Key kommt aus OMP_STREAM_KEY_FILE)".into());
    }
    omp_node_sdk::validate::url(u, &["rtmp", "rtmps"])?;
    Ok(u.to_string())
}

impl Settings {
    /// Einen Parameter ändern. `Err` mit Klartext.
    pub fn set(&mut self, name: &str, v: &Value) -> Result<(), String> {
        let num = |lo: u64, hi: u64| v.as_f64().filter(|x| x.fract() == 0.0 && *x >= lo as f64 && *x <= hi as f64).map(|x| x as u32).ok_or(format!("{name}: Zahl {lo}…{hi}"));
        match name {
            "stream.mode" => self.mode = Mode::parse(v.as_str().ok_or("Text erwartet")?)?,
            "stream.url" => self.url = validate_url(v.as_str().ok_or("Text erwartet")?)?,
            "stream.videoKbps" => self.video_kbps = num(100, 50_000)?,
            "stream.audioKbps" => self.audio_kbps = num(32, 512)?,
            "stream.height" => {
                let h = num(0, 2160)?;
                if h != 0 && h < 90 {
                    return Err("stream.height: 0 oder 90…2160".into());
                }
                self.height = h;
            }
            "stream.segmentSeconds" => self.segment_seconds = num(1, 30)?,
            "stream.enabled" => self.enabled = v.as_bool().ok_or("true/false erwartet")?,
            _ => return Err(format!("{name} unbekannt")),
        }
        Ok(())
    }

    pub fn get(&self, name: &str) -> Option<Value> {
        Some(match name {
            "stream.mode" => json!(self.mode.as_str()),
            "stream.url" => json!(self.url),
            "stream.videoKbps" => json!(self.video_kbps),
            "stream.audioKbps" => json!(self.audio_kbps),
            "stream.height" => json!(self.height),
            "stream.segmentSeconds" => json!(self.segment_seconds),
            "stream.enabled" => json!(self.enabled),
            _ => return None,
        })
    }
}

pub const SETTINGS: [&str; 7] = ["stream.mode", "stream.url", "stream.videoKbps", "stream.audioKbps", "stream.height", "stream.segmentSeconds", "stream.enabled"];

/// Dateiname aus der Anfrage `/hls/…` bzw. `/dash/…`: nur flache, harmlose Namen. Liefert Name und Medientyp.
pub fn served_file<'a>(mode: Mode, path: &'a str) -> Option<(&'a str, &'static str)> {
    let prefix = match mode {
        Mode::Hls => "/hls/",
        Mode::Dash => "/dash/",
        Mode::Rtmp => return None,
    };
    let name = path.split('?').next()?.strip_prefix(prefix)?;
    if name.starts_with('.') || !name.chars().all(|c| c.is_ascii_alphanumeric() || "._-".contains(c)) {
        return None;
    }
    let content_type = match name.rsplit_once('.')?.1 {
        "m3u8" => "application/vnd.apple.mpegurl",
        "ts" => "video/mp2t",
        "mpd" => "application/dash+xml",
        "m4s" | "mp4" => "video/mp4",
        _ => return None,
    };
    Some((name, content_type))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn url_must_be_rtmp_without_credentials() {
        assert_eq!(validate_url(" rtmp://h/live/ ").unwrap(), "rtmp://h/live");
        assert!(validate_url("rtmps://h:443/app").is_ok());
        assert!(validate_url("http://h/x").is_err());
        assert!(validate_url("rtmp://user:pw@h/app").is_err());
        assert!(validate_url("rtmp://h/a b").is_err());
    }

    #[test]
    fn settings_are_range_checked() {
        let mut s = Settings::default();
        assert!(s.set("stream.videoKbps", &json!(50)).is_err());
        assert!(s.set("stream.height", &json!(50)).is_err());
        assert!(s.set("stream.height", &json!(720)).is_ok());
        assert!(s.set("stream.enabled", &json!("ja")).is_err());
        for n in SETTINGS {
            assert!(s.get(n).is_some(), "{n}");
        }
    }

    #[test]
    fn served_files_cannot_leave_the_directory() {
        assert_eq!(served_file(Mode::Hls, "/hls/index.m3u8?x=1"), Some(("index.m3u8", "application/vnd.apple.mpegurl")));
        assert_eq!(served_file(Mode::Dash, "/dash/chunk-stream0-00001.m4s").unwrap().1, "video/mp4");
        for bad in ["/hls/../secret.ts", "/hls/a/b.ts", "/hls/.hidden.ts", "/hls/key", "/dash/index.m3u8x"] {
            assert!(served_file(Mode::Hls, bad).is_none(), "{bad}");
        }
        assert!(served_file(Mode::Rtmp, "/hls/index.m3u8").is_none());
    }
}
