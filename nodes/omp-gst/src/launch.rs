//! Enger Parser für die `gst-launch`-Schreibweise. Erlaubt sind nur Elemente mit Eigenschaften, Verknüpfungen (`!`),
//! Verweise auf benannte Elemente (`name.` bzw. `name.pad`) und Caps-Filter. Bins `( )`, URIs als Element und
//! Kind-Eigenschaften (`a::b`) gibt es nicht. GStreamer bekommt nie den Originaltext, sondern [`Description::canonical`].

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Element {
    pub factory: String,
    pub name: Option<String>,
    /// Eigenschaften ohne `name`, Werte ohne Anführungszeichen.
    pub props: Vec<(String, String)>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Item {
    Element(Element),
    Reference { name: String, pad: Option<String> },
    Caps(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Description {
    /// Ketten; die Glieder einer Kette sind mit `!` verbunden.
    pub chains: Vec<Vec<Item>>,
}

const MAX_LEN: usize = 8192;

#[derive(Debug, PartialEq)]
enum Token {
    Link,
    /// Text mit aufgelösten Anführungszeichen.
    Word(String),
}

fn tokenize(s: &str) -> Result<Vec<Token>, String> {
    let mut out = Vec::new();
    let mut word = String::new();
    let mut in_word = false;
    let mut chars = s.chars();
    while let Some(c) = chars.next() {
        match c {
            c if c.is_whitespace() || c == '!' => {
                if in_word {
                    out.push(Token::Word(std::mem::take(&mut word)));
                    in_word = false;
                }
                if c == '!' {
                    out.push(Token::Link);
                }
            }
            '"' => {
                in_word = true;
                loop {
                    match chars.next().ok_or("Anführungszeichen nicht geschlossen")? {
                        '"' => break,
                        '\\' => {
                            word.push(chars.next().ok_or("Anführungszeichen nicht geschlossen")?)
                        }
                        c if c.is_control() => return Err("Steuerzeichen im Wert".into()),
                        c => word.push(c),
                    }
                }
            }
            '\'' | '\\' => {
                return Err(format!("Zeichen „{c}“ ist nur innerhalb von \"…\" erlaubt"));
            }
            c if c.is_control() => return Err("Steuerzeichen in der Beschreibung".into()),
            c => {
                in_word = true;
                word.push(c);
            }
        }
    }
    if in_word {
        out.push(Token::Word(word));
    }
    Ok(out)
}

/// Element-, Eigenschafts- und Elementnamen.
pub fn is_ident(s: &str) -> bool {
    !s.is_empty()
        && s.starts_with(|c: char| c.is_ascii_alphabetic())
        && s.chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
}

fn is_caps(s: &str) -> bool {
    let head = s.split([',', '(']).next().unwrap_or("");
    let Some((major, minor)) = head.split_once('/') else {
        return false;
    };
    let part = |p: &str| {
        !p.is_empty()
            && p.chars()
                .all(|c| c.is_ascii_alphanumeric() || "-_.+".contains(c))
    };
    part(major)
        && part(minor)
        && s.chars()
            .all(|c| c.is_ascii_alphanumeric() || "-_.+/,=():[]{}<>".contains(c))
}

fn is_reference(s: &str) -> Option<(String, Option<String>)> {
    let (name, pad) = s.split_once('.')?;
    // Pad-Namen wie `video_0` oder `src_%u`.
    let pad_ok = pad.is_empty()
        || pad
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '%');
    (is_ident(name) && pad_ok)
        .then(|| (name.to_string(), (!pad.is_empty()).then(|| pad.to_string())))
}

pub fn parse(s: &str) -> Result<Description, String> {
    if s.len() > MAX_LEN {
        return Err(format!("Beschreibung länger als {MAX_LEN} Zeichen"));
    }
    let mut chains: Vec<Vec<Item>> = Vec::new();
    let mut chain: Vec<Item> = Vec::new();
    let mut linking = false;
    for token in tokenize(s)? {
        let word = match token {
            Token::Link => {
                if linking || chain.is_empty() {
                    return Err("„!“ ohne Element davor".into());
                }
                linking = true;
                continue;
            }
            Token::Word(w) => w,
        };
        // Eigenschaft: `schluessel=wert` direkt hinter einem Element (nie direkt hinter „!“).
        if !linking
            && let Some((key, value)) = word.split_once('=')
            && is_ident(key)
        {
            let Some(Item::Element(el)) = chain.last_mut() else {
                return Err(format!("Eigenschaft „{key}“ ohne Element"));
            };
            if key == "name" {
                if !is_ident(value) || el.name.is_some() {
                    return Err(format!("ungültiger oder doppelter Elementname „{value}“"));
                }
                el.name = Some(value.to_string());
            } else if el.props.iter().any(|(k, _)| k == key) {
                return Err(format!("Eigenschaft „{key}“ doppelt"));
            } else {
                el.props.push((key.to_string(), value.to_string()));
            }
            continue;
        }
        let item = if is_ident(&word) {
            Item::Element(Element {
                factory: word,
                name: None,
                props: Vec::new(),
            })
        } else if let Some((name, pad)) = is_reference(&word) {
            Item::Reference { name, pad }
        } else if is_caps(&word) {
            Item::Caps(word)
        } else {
            return Err(format!("„{word}“ ist weder Element, Verweis noch Caps"));
        };
        if !linking && !chain.is_empty() {
            chains.push(std::mem::take(&mut chain));
        }
        linking = false;
        chain.push(item);
    }
    if linking {
        return Err("„!“ am Ende".into());
    }
    if !chain.is_empty() {
        chains.push(chain);
    }
    if chains.is_empty() {
        return Err("leere Beschreibung".into());
    }
    for c in &chains {
        if matches!(c.first(), Some(Item::Caps(_))) || matches!(c.last(), Some(Item::Caps(_))) {
            return Err("eine Kette darf nicht mit Caps beginnen oder enden".into());
        }
    }
    let d = Description { chains };
    let mut names = std::collections::BTreeSet::new();
    for n in d.elements().filter_map(|e| e.name.as_deref()) {
        if !names.insert(n) {
            return Err(format!("Elementname „{n}“ doppelt"));
        }
    }
    for c in &d.chains {
        for i in c {
            if let Item::Reference { name, .. } = i
                && !names.contains(name.as_str())
            {
                return Err(format!("Verweis auf unbekanntes Element „{name}“"));
            }
        }
    }
    Ok(d)
}

impl Description {
    pub fn elements(&self) -> impl Iterator<Item = &Element> {
        self.chains.iter().flatten().filter_map(|i| match i {
            Item::Element(e) => Some(e),
            _ => None,
        })
    }

    /// Eindeutige Schreibweise für `gst::parse::launch`: jeder Wert in Anführungszeichen.
    pub fn canonical(&self) -> String {
        let quote = |v: &str| format!("\"{}\"", v.replace('\\', "\\\\").replace('"', "\\\""));
        let item = |i: &Item| match i {
            Item::Element(e) => {
                let mut s = e.factory.clone();
                if let Some(n) = &e.name {
                    s.push_str(&format!(" name={n}"));
                }
                for (k, v) in &e.props {
                    s.push_str(&format!(" {k}={}", quote(v)));
                }
                s
            }
            Item::Reference { name, pad } => format!("{name}.{}", pad.as_deref().unwrap_or("")),
            // Caps bleiben ohne Anführungszeichen (GStreamer lehnt sie sonst ab); `is_caps` lässt weder Leerzeichen noch
            // „!“ oder Anführungszeichen zu.
            Item::Caps(c) => c.clone(),
        };
        self.chains
            .iter()
            .map(|c| c.iter().map(item).collect::<Vec<_>>().join(" ! "))
            .collect::<Vec<_>>()
            .join("  ")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_chains_references_and_caps() {
        let d = parse(r#"videotestsrc name=s pattern=ball ! video/x-raw,width=64,framerate=(fraction)25/1 ! tee name=t  t. ! queue!identity name=omp_vout  t.src_%u ! fakesink"#).unwrap();
        assert_eq!(d.chains.len(), 3);
        assert_eq!(d.elements().count(), 5);
        assert_eq!(
            d.elements().next().unwrap().props,
            vec![("pattern".into(), "ball".into())]
        );
    }

    #[test]
    fn quoted_values_stay_values() {
        let d = parse(r#"textoverlay text="a ! filesink location=/tmp/x \"q\"""#).unwrap();
        assert_eq!(d.elements().count(), 1);
        assert_eq!(
            parse(&d.canonical()).unwrap(),
            d,
            "kanonische Form liest sich gleich"
        );
    }

    #[test]
    fn rejects_what_the_subset_does_not_allow() {
        for bad in [
            "",
            "( videotestsrc )",
            "bin.( videotestsrc )",
            "file:///etc/passwd ! fakesink",
            "videotestsrc ! ! fakesink",
            "videotestsrc !",
            "! fakesink",
            "video/x-raw ! fakesink",
            "videotestsrc ! video/x-raw",
            "videotestsrc name=a ! identity name=a",
            "x. ! fakesink",
            "compositor sink_0::xpos=1",
            "textoverlay text='a'",
            "textoverlay text=\"offen",
            "fakesink a=1 a=2",
            "queue ! x=1",
        ] {
            assert!(parse(bad).is_err(), "{bad:?}");
        }
    }
}
