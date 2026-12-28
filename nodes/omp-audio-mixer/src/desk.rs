//! Seiten des Touch-Pults (Kap. 142): je Seite ein Name und die Kanäle darauf. Sie liegen im Node, damit sie
//! Neustart, Gerätetausch und Browserwechsel überleben.

use serde_json::{Value, json};

pub const MAX_PAGES: usize = 12;
pub const MAX_CHANNELS_PER_PAGE: usize = 16;
pub const MAX_LABEL: usize = 24;

#[derive(Clone, Debug, PartialEq)]
pub struct Page {
    pub label: String,
    pub channels: Vec<String>,
}

pub fn to_json(pages: &[Page]) -> Value {
    Value::Array(pages.iter().map(|p| json!({"label": p.label, "channels": p.channels})).collect())
}

/// Liest und prüft die Seiten; `known` = vorhandene Kanal-IDs (`None` beim Wiederherstellen eines Stands).
pub fn from_json(doc: &Value, known: Option<&[String]>) -> Option<Vec<Page>> {
    let list = doc.as_array()?;
    if list.len() > MAX_PAGES {
        return None;
    }
    list.iter()
        .map(|p| {
            let label = p.get("label")?.as_str()?.trim().to_string();
            let channels: Vec<String> = p.get("channels")?.as_array()?.iter().map(|c| c.as_str().map(str::to_string)).collect::<Option<_>>()?;
            let unknown = known.is_some_and(|known| channels.iter().any(|c| !known.contains(c)));
            (!label.is_empty() && label.chars().count() <= MAX_LABEL && channels.len() <= MAX_CHANNELS_PER_PAGE && !unknown)
                .then_some(Page { label, channels })
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_and_rejection() {
        let known = vec!["ch1".to_string(), "ch2".to_string()];
        let doc = json!([{"label": " Mikros ", "channels": ["ch2", "ch1"]}]);
        let pages = from_json(&doc, Some(&known)).unwrap();
        assert_eq!(pages[0].label, "Mikros");
        assert_eq!(from_json(&to_json(&pages), Some(&known)), Some(pages));
        assert_eq!(from_json(&json!([]), Some(&known)), Some(vec![]));
        for bad in [json!({}), json!([{"label": "", "channels": []}]), json!([{"label": "x", "channels": ["ch9"]}]), json!([{"label": "x".repeat(25), "channels": []}]), json!(vec![json!({"label": "x", "channels": []}); 13])] {
            assert_eq!(from_json(&bad, Some(&known)), None, "{bad}");
        }
        assert!(from_json(&json!([{"label": "x", "channels": ["ch9"]}]), None).is_some(), "alter Stand mit entferntem Kanal");
    }
}
