//! Liste der Aufnahmen im Speicher (`tams.recordings`): je Flow Bezeichnung, Art und belegter Zeitbereich.
//! Grundlage der Asset-Verwaltung, um Ausschnitte ohne Kopie in die Media-Library zu übernehmen.

use omp_tams::client::{Client, SegmentQuery};
use serde_json::{json, Value};

/// Mehr Flows zeigt die Liste nicht; die Abfrage kostet je Flow zwei Anfragen.
const MAX_LISTED: usize = 200;

/// Anfang und Ende eines Zeitbereichs `[s:n_s:n)`.
fn bounds(timerange: &str) -> Option<(&str, &str)> {
    let inner = timerange.strip_prefix('[').or_else(|| timerange.strip_prefix('('))?;
    let inner = inner.strip_suffix(')').or_else(|| inner.strip_suffix(']'))?;
    inner.split_once('_').filter(|(a, b)| !a.is_empty() && !b.is_empty())
}

/// Ein Eintrag je Video-/Ton-Flow mit Inhalt, neueste zuerst.
pub fn list(client: &Client) -> Result<Value, String> {
    let flows = client.list_flows(5000).map_err(|e| e.to_string())?;
    let mut out: Vec<(String, Value)> = Vec::new();
    for flow in &flows {
        if out.len() >= MAX_LISTED {
            break;
        }
        let Some(id) = flow["id"].as_str() else { continue };
        let format = match flow["format"].as_str().unwrap_or("") {
            f if f.ends_with(":video") => "video",
            f if f.ends_with(":audio") => "audio",
            _ => continue,
        };
        let edge = |reverse: bool| {
            let q = SegmentQuery { reverse_order: reverse, limit: Some(1), ..Default::default() };
            client.segments_page(id, &q, None).map(|p| p.segments.into_iter().next().map(|s| s.timerange)).map_err(|e| e.to_string())
        };
        let (Some(first), Some(last)) = (edge(false)?, edge(true)?) else { continue };
        let (Some((start, _)), Some((_, end))) = (bounds(&first), bounds(&last)) else { continue };
        // Sortierschlüssel: Sekunden mit fester Breite.
        let key = format!("{:0>12}", end.split(':').next().unwrap_or(""));
        out.push((key, json!({"id": id, "format": format, "label": flow["label"].as_str().unwrap_or(""), "start": start, "end": end})));
    }
    out.sort_by(|a, b| b.0.cmp(&a.0));
    Ok(Value::Array(out.into_iter().map(|(_, v)| v).collect()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bounds_of_a_timerange() {
        assert_eq!(bounds("[10:0_12:500)"), Some(("10:0", "12:500")));
        assert_eq!(bounds("_"), None);
        assert_eq!(bounds("[10:0_)"), None);
    }
}
