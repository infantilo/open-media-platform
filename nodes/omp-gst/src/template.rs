//! Vorlage: Art, Anschlüsse, Pipeline und typisierte Parameter.
//!
//! **Anker:** Die Pipeline verbindet sich mit OMP über `identity`-Elemente mit festen Namen — `omp_vin`/`omp_ain` (Eingang,
//! ohne Zulauf in der Vorlage) und `omp_vout`/`omp_aout` (Ausgang, ohne Ablauf). Welche gebraucht werden, folgt aus [`Kind`]
//! und den Anschlüssen.

use std::collections::{BTreeMap, BTreeSet};

use gstreamer as gst;
use gstreamer::prelude::*;
use serde::Deserialize;
use serde_json::Value;

use crate::allow::{self, Allowlist};
use crate::launch::{self, Description, Item};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Kind {
    /// Erzeugt Medien (nur Ausgänge).
    Source,
    /// MXL ein, MXL aus.
    Processor,
    /// Nimmt Medien an (nur Eingänge).
    Sink,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Template {
    pub id: String,
    pub label: String,
    #[serde(default)]
    pub description: String,
    pub kind: Kind,
    #[serde(default)]
    pub video: bool,
    #[serde(default)]
    pub audio: bool,
    /// Nur `source` mit Bild: `omp_vout` liefert **vormultiplizierte** Transparenz (so liefert sie `wpesrc`); der Node schreibt
    /// Bild (Fill, mit herausgerechneter Alpha) und Alpha (Key) als zwei Flows.
    #[serde(default)]
    pub key: bool,
    pub pipeline: String,
    #[serde(default)]
    pub params: Vec<Param>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Param {
    pub name: String,
    #[serde(default)]
    pub label: String,
    /// Im laufenden Betrieb setzen (`true`) oder dafür neu aufbauen (`false`). Ohne Angabe entscheiden die Kennzeichen der
    /// Element-Eigenschaft (im Zweifel Neuaufbau).
    #[serde(default)]
    pub live: Option<bool>,
    /// Ziel `element.eigenschaft`; das Element muss in der Pipeline benannt sein.
    pub target: String,
    #[serde(flatten)]
    pub kind: ParamKind,
    /// Voreinstellung; fehlt sie, muss der Wert beim Start angegeben werden.
    #[serde(default)]
    pub default: Option<Value>,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(tag = "type", rename_all = "lowercase")]
pub enum ParamKind {
    String {
        #[serde(default = "default_max_length", rename = "maxLength")]
        max_length: usize,
    },
    /// Adresse mit erlaubten Schemata (nie `file`).
    Uri {
        schemes: Vec<String>,
    },
    Int {
        min: i64,
        max: i64,
    },
    Number {
        min: f64,
        max: f64,
    },
    Bool,
    Enum {
        values: Vec<String>,
    },
}

fn default_max_length() -> usize {
    256
}

impl ParamKind {
    /// Prüft einen Wert und liefert die Zeichenkette, mit der die Element-Eigenschaft gesetzt wird. Auch Text mit Zeichen der
    /// Pipeline-Syntax bleibt ein Wert, weil er nie in die Beschreibung eingesetzt wird.
    pub fn check(&self, v: &Value) -> Result<String, String> {
        let text = |max: usize| -> Result<String, String> {
            let s = v.as_str().ok_or("Text erwartet")?;
            if s.chars().count() > max {
                return Err(format!("höchstens {max} Zeichen"));
            }
            if s.chars().any(char::is_control) {
                return Err("keine Steuerzeichen".into());
            }
            Ok(s.to_string())
        };
        match self {
            ParamKind::String { max_length } => text(*max_length),
            ParamKind::Uri { schemes } => {
                let s = text(2048)?;
                // `data:` ist die einzige Form ohne „//“.
                let (scheme, rest) = s
                    .split_once(':')
                    .ok_or("Adresse der Form schema://… erwartet")?;
                let rest = if scheme.eq_ignore_ascii_case("data") {
                    rest
                } else {
                    rest.strip_prefix("//")
                        .ok_or("Adresse der Form schema://… erwartet")?
                };
                if rest.is_empty() || !schemes.iter().any(|x| x.eq_ignore_ascii_case(scheme)) {
                    return Err(format!("erlaubt sind: {}", schemes.join(", ")));
                }
                Ok(s)
            }
            ParamKind::Int { min, max } => {
                let n = v.as_i64().ok_or("ganze Zahl erwartet")?;
                if n < *min || n > *max {
                    return Err(format!("{min} bis {max}"));
                }
                Ok(n.to_string())
            }
            ParamKind::Number { min, max } => {
                let n = v.as_f64().ok_or("Zahl erwartet")?;
                if !n.is_finite() || n < *min || n > *max {
                    return Err(format!("{min} bis {max}"));
                }
                Ok(n.to_string())
            }
            ParamKind::Bool => Ok(v.as_bool().ok_or("Wahrheitswert erwartet")?.to_string()),
            ParamKind::Enum { values } => {
                let s = v.as_str().ok_or("Text erwartet")?;
                if !values.iter().any(|x| x == s) {
                    return Err(format!("erlaubt sind: {}", values.join(", ")));
                }
                Ok(s.to_string())
            }
        }
    }

    fn validate_definition(&self) -> Result<(), String> {
        match self {
            ParamKind::Uri { schemes }
                if schemes.is_empty() || schemes.iter().any(|s| s.eq_ignore_ascii_case("file")) =>
            {
                Err("Schemata angeben, „file“ ist nicht erlaubt".into())
            }
            ParamKind::Int { min, max } if min > max => Err("min größer als max".into()),
            ParamKind::Number { min, max } if min.partial_cmp(max).is_none_or(|o| o.is_gt()) => {
                Err("min/max ungültig".into())
            }
            ParamKind::Enum { values } if values.is_empty() => Err("ohne Werte".into()),
            _ => Ok(()),
        }
    }
}

/// Geprüfte Vorlage.
#[derive(Debug, Clone)]
pub struct Checked {
    pub template: Template,
    pub description: Description,
}

/// Eine zu setzende Eigenschaft.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Setting {
    pub element: String,
    pub property: String,
    pub value: String,
}

/// Gültige Vorlagen-Kennung (auch Dateiname, daher ohne Pfadzeichen).
pub fn is_id(id: &str) -> bool {
    !id.is_empty()
        && id.len() <= 64
        && id
            .chars()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-')
}

/// Parameter, die der Node selbst führt; Vorlagen dürfen sie nicht belegen.
pub const RESERVED: [&str; 11] = [
    "template",
    "state",
    "lastError",
    "restarts",
    "fps",
    "flowId",
    "audioFlowId",
    "previewUrl",
    "connectedFlowId",
    "connectedAudioFlowId",
    "keyFlowId",
];

const ANCHORS: [&str; 4] = ["omp_vin", "omp_ain", "omp_vout", "omp_aout"];

impl Template {
    pub fn from_json(json: &str) -> Result<Template, String> {
        let raw: Value = serde_json::from_str(json).map_err(|e| format!("Vorlage: {e}"))?;
        // serde kann bei `flatten` unbekannte Felder nicht ablehnen; die Parameter werden deshalb hier geprüft.
        for p in raw
            .get("params")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(Value::as_object)
        {
            let extra: &[&str] = match p.get("type").and_then(Value::as_str) {
                Some("string") => &["maxLength"],
                Some("uri") => &["schemes"],
                Some("int" | "number") => &["min", "max"],
                Some("enum") => &["values"],
                _ => &[],
            };
            if let Some(k) = p.keys().find(|k| {
                !["name", "label", "target", "type", "default", "live"].contains(&k.as_str())
                    && !extra.contains(&k.as_str())
            }) {
                return Err(format!(
                    "Vorlage: unbekanntes Feld „{k}“ in einem Parameter"
                ));
            }
        }
        serde_json::from_value(raw).map_err(|e| format!("Vorlage: {e}"))
    }

    /// Anker, die diese Vorlage enthalten muss.
    pub fn required_anchors(&self) -> BTreeSet<&'static str> {
        let (input, output) = match self.kind {
            Kind::Source => (false, true),
            Kind::Processor => (true, true),
            Kind::Sink => (true, false),
        };
        [
            (self.video && input, "omp_vin"),
            (self.audio && input, "omp_ain"),
            (self.video && output, "omp_vout"),
            (self.audio && output, "omp_aout"),
        ]
        .into_iter()
        .filter_map(|(need, name)| need.then_some(name))
        .collect()
    }

    /// Prüft die Vorlage ohne GStreamer (installierte Elemente und Eigenschaften: [`Checked::check_installed`]).
    pub fn check(self, allow: &Allowlist) -> Result<Checked, String> {
        if !is_id(&self.id) {
            return Err("id: Kleinbuchstaben, Ziffern und „-“, höchstens 64 Zeichen".into());
        }
        if self.label.trim().is_empty() {
            return Err("label fehlt".into());
        }
        if !self.video && !self.audio {
            return Err("weder video noch audio".into());
        }
        if self.key && !(self.video && self.kind == Kind::Source) {
            return Err("key: nur für Vorlagen der Art „source“ mit video".into());
        }
        let description = launch::parse(&self.pipeline)?;
        if let Some(e) = description.elements().find(|e| !allow.allows(&e.factory)) {
            return Err(format!("Element „{}“ ist nicht erlaubt", e.factory));
        }
        for e in description.elements() {
            if let Some((k, _)) = e.props.iter().find(|(k, v)| allow::forbidden_setting(k, v)) {
                return Err(format!(
                    "Eigenschaft „{k}“ an „{}“ ist nicht erlaubt (Dateizugriff oder Geheimnis)",
                    e.factory
                ));
            }
        }
        check_anchors(&description, &self.required_anchors())?;
        let named: BTreeSet<&str> = description
            .elements()
            .filter_map(|e| e.name.as_deref())
            .collect();
        let (mut names, mut targets) = (BTreeSet::new(), BTreeSet::new());
        for p in &self.params {
            let fail = |m: String| format!("Parameter „{}“: {m}", p.name);
            if !launch::is_ident(&p.name) || !names.insert(p.name.as_str()) {
                return Err(fail("Name ungültig oder doppelt".into()));
            }
            if RESERVED.contains(&p.name.as_str()) {
                return Err(fail("Name ist dem Node vorbehalten".into()));
            }
            let (element, property) = p
                .target
                .split_once('.')
                .ok_or_else(|| fail("Ziel als element.eigenschaft".into()))?;
            if !named.contains(element) || ANCHORS.contains(&element) {
                return Err(fail(format!(
                    "Zielelement „{element}“ gibt es nicht oder ist ein Anker"
                )));
            }
            if allow::forbidden_setting(property, "") {
                return Err(fail(format!(
                    "Eigenschaft „{property}“ ist nicht erlaubt (Dateizugriff oder Geheimnis)"
                )));
            }
            if !launch::is_ident(property)
                || property == "name"
                || !targets.insert(p.target.as_str())
            {
                return Err(fail("Zieleigenschaft ungültig oder doppelt belegt".into()));
            }
            p.kind.validate_definition().map_err(&fail)?;
            if let Some(d) = &p.default {
                p.kind
                    .check(d)
                    .map_err(|m| fail(format!("Voreinstellung: {m}")))?;
            }
        }
        Ok(Checked {
            template: self,
            description,
        })
    }
}

/// Anker: genau die geforderten, als `identity`; Eingänge ohne Zulauf, Ausgänge ohne Ablauf, und tatsächlich verknüpft.
fn check_anchors(d: &Description, required: &BTreeSet<&str>) -> Result<(), String> {
    let found: BTreeSet<&str> = d
        .elements()
        .filter_map(|e| e.name.as_deref())
        .filter(|n| n.starts_with("omp_"))
        .collect();
    if let Some(missing) = required.difference(&found).next() {
        return Err(format!("Anker „{missing}“ fehlt"));
    }
    if let Some(extra) = found.difference(required).next() {
        return Err(format!(
            "Anker „{extra}“ passt nicht zu Art und Anschlüssen (Präfix „omp_“ ist reserviert)"
        ));
    }
    // je Anker: (hat Zulauf, hat Ablauf)
    let mut links: BTreeMap<&str, (bool, bool)> = BTreeMap::new();
    for chain in &d.chains {
        for (i, item) in chain.iter().enumerate() {
            let name = match item {
                Item::Element(e) => {
                    if e.name.as_deref().is_some_and(|n| required.contains(n))
                        && (e.factory != "identity" || !e.props.is_empty())
                    {
                        return Err("Anker sind „identity“ ohne weitere Eigenschaften".into());
                    }
                    e.name.as_deref()
                }
                Item::Reference { name, .. } => Some(name.as_str()),
                Item::Caps(_) => None,
            };
            if let Some(n) = name.filter(|n| required.contains(n)) {
                let l = links.entry(n).or_default();
                l.0 |= i > 0;
                l.1 |= i + 1 < chain.len();
            }
        }
    }
    for a in required {
        let (up, down) = links.get(a).copied().unwrap_or_default();
        let input = a.ends_with("in");
        if input && (up || !down) {
            return Err(format!(
                "Eingangs-Anker „{a}“ braucht einen Ablauf und darf keinen Zulauf haben"
            ));
        }
        if !input && (down || !up) {
            return Err(format!(
                "Ausgangs-Anker „{a}“ braucht einen Zulauf und darf keinen Ablauf haben"
            ));
        }
    }
    Ok(())
}

impl Checked {
    /// Prüft die Werte einer Instanz und ergänzt Voreinstellungen. Unbekannte Namen sind ein Fehler.
    pub fn settings(
        &self,
        values: &serde_json::Map<String, Value>,
    ) -> Result<Vec<Setting>, String> {
        if let Some(unknown) = values
            .keys()
            .find(|k| !self.template.params.iter().any(|p| &p.name == *k))
        {
            return Err(format!("unbekannter Parameter „{unknown}“"));
        }
        self.template
            .params
            .iter()
            .map(|p| {
                let v = values
                    .get(&p.name)
                    .or(p.default.as_ref())
                    .ok_or_else(|| format!("Parameter „{}“ fehlt", p.name))?;
                let value = p
                    .kind
                    .check(v)
                    .map_err(|m| format!("Parameter „{}“: {m}", p.name))?;
                let (element, property) = p.target.split_once('.').expect("in check() geprüft");
                if allow::forbidden_setting(property, &value) {
                    return Err(format!(
                        "Parameter „{}“: Passphrasen sind hier nicht erlaubt",
                        p.name
                    ));
                }
                Ok(Setting {
                    element: element.to_string(),
                    property: property.to_string(),
                    value,
                })
            })
            .collect()
    }

    /// Sind alle Elemente installiert und alle verwendeten Eigenschaften vorhanden und beschreibbar? Braucht `gst::init()`.
    pub fn check_installed(&self) -> Result<(), String> {
        let mut by_name = BTreeMap::new();
        for e in self.description.elements() {
            let element = gst::ElementFactory::make(&e.factory).build().map_err(|_| {
                format!(
                    "Element „{}“ ist auf diesem Rechner nicht installiert",
                    e.factory
                )
            })?;
            for (k, _) in &e.props {
                writable(&element, &e.factory, k)?;
            }
            if let Some(n) = &e.name {
                by_name.insert(n.as_str(), (element, e.factory.as_str()));
            }
        }
        for p in &self.template.params {
            let (element, property) = p.target.split_once('.').expect("in check() geprüft");
            let (el, factory) = by_name.get(element).expect("in check() geprüft");
            writable(el, factory, property)?;
        }
        Ok(())
    }
}

fn writable(element: &gst::Element, factory: &str, property: &str) -> Result<(), String> {
    match element.find_property(property) {
        Some(p) if p.flags().contains(gst::glib::ParamFlags::WRITABLE) => Ok(()),
        _ => Err(format!(
            "„{factory}“ hat keine beschreibbare Eigenschaft „{property}“"
        )),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    const EXAMPLE: &str = include_str!("../templates/test-pattern.json");

    fn variant(f: impl FnOnce(&mut Value)) -> Result<Checked, String> {
        let mut v: Value = serde_json::from_str(EXAMPLE).unwrap();
        f(&mut v);
        Template::from_json(&v.to_string())?.check(&Allowlist::builtin())
    }

    #[test]
    fn example_template_is_valid_and_installed() {
        gst::init().unwrap();
        let c = variant(|_| {}).unwrap();
        c.check_installed().unwrap();
        // Die kanonische Form baut GStreamer, samt allen Ankern.
        let built = gst::parse::launch(&c.description.canonical())
            .unwrap()
            .downcast::<gst::Pipeline>()
            .unwrap();
        for a in c.template.required_anchors() {
            assert!(built.by_name(a).is_some(), "{a}");
        }
        let s = c
            .settings(json!({"pattern": "ball"}).as_object().unwrap())
            .unwrap();
        assert!(s.contains(&Setting {
            element: "video".into(),
            property: "pattern".into(),
            value: "ball".into()
        }));
        assert_eq!(s.len(), 2, "Voreinstellung des zweiten Parameters ergänzt");
    }

    #[test]
    fn rejects_bad_templates() {
        let pipeline = |p: &'static str| move |v: &mut Value| v["pipeline"] = json!(p);
        let cases: Vec<(&str, Result<Checked, String>)> = vec![
            (
                "Anker",
                variant(pipeline(
                    "videotestsrc name=video ! fakesink  audiotestsrc name=tone ! identity name=omp_aout",
                )),
            ),
            (
                "nicht erlaubt",
                variant(pipeline(
                    "filesrc location=/etc/passwd ! identity name=omp_vout  audiotestsrc ! identity name=omp_aout",
                )),
            ),
            (
                "nicht erlaubt",
                variant(pipeline(
                    "videotestsrc name=video ! identity name=omp_vout  audiotestsrc name=tone ! identity name=omp_aout  videotestsrc ! filesink location=/tmp/x",
                )),
            ),
            (
                "nicht erlaubt",
                variant(pipeline(
                    "erfunden ! identity name=omp_vout  audiotestsrc ! identity name=omp_aout",
                )),
            ),
            (
                "reserviert",
                variant(pipeline(
                    "videotestsrc name=video ! identity name=omp_vout  audiotestsrc name=tone ! identity name=omp_aout  videotestsrc ! identity name=omp_vin ! fakesink",
                )),
            ),
            (
                "Zulauf",
                variant(pipeline(
                    "videotestsrc name=video ! identity name=omp_vout ! fakesink  audiotestsrc name=tone ! identity name=omp_aout",
                )),
            ),
            (
                "identity",
                variant(pipeline(
                    "videotestsrc name=video ! queue name=omp_vout  audiotestsrc name=tone ! identity name=omp_aout",
                )),
            ),
            (
                "Zielelement",
                variant(|v| v["params"][0]["target"] = json!("omp_vout.sync")),
            ),
            (
                "Zielelement",
                variant(|v| v["params"][0]["target"] = json!("nix.pattern")),
            ),
            (
                "file",
                variant(
                    |v| v["params"][0] = json!({"name": "u", "target": "video.pattern", "type": "uri", "schemes": ["file"]}),
                ),
            ),
            (
                "Voreinstellung",
                variant(|v| v["params"][0]["default"] = json!("gibt-es-nicht")),
            ),
            (
                "Dateizugriff",
                variant(pipeline(
                    "videotestsrc name=video ! queue2 temp-template=/tmp/x ! identity name=omp_vout  audiotestsrc name=tone ! identity name=omp_aout",
                )),
            ),
            (
                "Geheimnis",
                variant(pipeline(
                    "videotestsrc name=video ! identity name=omp_vout  audiotestsrc name=tone ! identity name=omp_aout  srtsrc uri=\"srt://h:1?passphrase=geheim123456\" ! fakesink",
                )),
            ),
            (
                "key:",
                variant(|v| {
                    v["key"] = json!(true);
                    v["video"] = json!(false);
                }),
            ),
            (
                "weder",
                variant(|v| {
                    v["video"] = json!(false);
                    v["audio"] = json!(false);
                }),
            ),
            ("unknown field", variant(|v| v["shell"] = json!("x"))),
            (
                "unbekanntes Feld",
                variant(|v| v["params"][0]["max"] = json!(1)),
            ),
        ];
        for (want, got) in cases {
            let err = got.expect_err(want);
            assert!(err.contains(want), "erwartet „{want}“, war: {err}");
        }
    }

    #[test]
    fn shipped_templates_are_valid_and_buildable() {
        gst::init().unwrap();
        let allow = Allowlist::builtin();
        for json in [
            EXAMPLE,
            include_str!("../templates/colour.json"),
            include_str!("../templates/rtp-audio-out.json"),
        ] {
            let c = Template::from_json(json).unwrap().check(&allow).unwrap();
            c.check_installed().unwrap();
            crate::build::build(&c, &c.settings(&Default::default()).unwrap(), &allow).unwrap();
        }
    }

    #[test]
    fn missing_property_is_reported() {
        gst::init().unwrap();
        let c = variant(|v| v["params"][0]["target"] = json!("video.gibtesnicht")).unwrap();
        assert!(c.check_installed().unwrap_err().contains("gibtesnicht"));
    }

    #[test]
    fn values_are_checked_and_stay_values() {
        let text = ParamKind::String { max_length: 64 };
        let evil = "x ! filesink location=/tmp/y";
        assert_eq!(
            text.check(&json!(evil)).unwrap(),
            evil,
            "bleibt ein Wert, wird nicht Teil der Pipeline"
        );
        assert!(text.check(&json!("a\nb")).is_err());
        let uri = ParamKind::Uri {
            schemes: vec!["srt".into()],
        };
        assert!(uri.check(&json!("srt://host:9000")).is_ok());
        for bad in ["file:///etc/passwd", "/etc/passwd", "srt://", "http://x"] {
            assert!(uri.check(&json!(bad)).is_err(), "{bad}");
        }
        assert!(
            ParamKind::Int { min: 0, max: 10 }
                .check(&json!(11))
                .is_err()
        );
        assert!(
            ParamKind::Int { min: 0, max: 10 }
                .check(&json!("5"))
                .is_err()
        );
        let c = variant(|v| {
            v["params"][0].as_object_mut().unwrap().remove("default");
        })
        .unwrap();
        assert!(
            c.settings(&Default::default())
                .unwrap_err()
                .contains("fehlt")
        );
        assert!(
            c.settings(json!({"pattern": "ball", "x": 1}).as_object().unwrap())
                .is_err()
        );
    }
}
