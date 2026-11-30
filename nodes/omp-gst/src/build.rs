//! Baut die Pipeline einer geprüften Vorlage und **bewacht** sie: auch Elemente, die erst zur Laufzeit in einem Bin
//! entstehen, müssen erlaubt sein. Ein verbotenes Element wird gesperrt (bleibt in `NULL`) und als Verstoß gemeldet.

use std::sync::{Arc, Mutex};

use gstreamer as gst;
use gstreamer::glib;
use gstreamer::prelude::*;

use crate::allow::Allowlist;
use crate::template::{Checked, Setting};

/// Erster festgestellter Verstoß (leer = keiner).
pub type Violation = Arc<Mutex<Option<String>>>;

/// Pipeline der Vorlage, Parameter gesetzt, Zustand `NULL`. Braucht `gst::init()`.
pub fn build(
    checked: &Checked,
    settings: &[Setting],
    allow: &Allowlist,
) -> Result<(gst::Pipeline, Violation), String> {
    let element = gst::parse::launch_full(
        &checked.description.canonical(),
        None,
        gst::ParseFlags::FATAL_ERRORS,
    )
    .map_err(|e| format!("Pipeline: {e}"))?;
    let pipeline = element
        .downcast::<gst::Pipeline>()
        .map_err(|_| "Pipeline: nur ein einzelnes Element".to_string())?;
    let violation: Violation = Arc::new(Mutex::new(None));
    guard(&pipeline, allow, &violation)?;
    for s in settings {
        apply(&pipeline, s)?;
    }
    Ok((pipeline, violation))
}

/// Prüft alle vorhandenen und alle später hinzukommenden Elemente. **Vor** dem Anhängen eigener Ausgänge aufrufen; was danach
/// direkt in die oberste Pipeline kommt (MXL, Vorschau), stammt vom Node und wird nicht geprüft.
fn guard(pipeline: &gst::Pipeline, allow: &Allowlist, violation: &Violation) -> Result<(), String> {
    for element in pipeline.iterate_recurse().into_iter() {
        let element = element.map_err(|e| format!("Pipeline durchsuchen: {e}"))?;
        let nested = element
            .parent()
            .is_some_and(|p| &p != pipeline.upcast_ref::<gst::Object>());
        check(&element, nested, allow)?;
    }
    let (allow, violation) = (allow.clone(), violation.clone());
    pipeline.connect_deep_element_added(move |top, bin, element| {
        if bin == top.upcast_ref::<gst::Bin>() {
            return;
        }
        if let Err(e) = check(element, true, &allow) {
            element.set_locked_state(true);
            violation.lock().expect("lock poisoned").get_or_insert(e);
        }
    });
    Ok(())
}

fn check(element: &gst::Element, nested: bool, allow: &Allowlist) -> Result<(), String> {
    // Ohne Fabrik (von Hand erzeugter Bin) gibt es nichts zu erlauben.
    let name = element
        .factory()
        .map(|f| f.name().to_string())
        .unwrap_or_else(|| element.type_().name().to_string());
    let ok = if nested {
        allow.allows_internal(&name)
    } else {
        allow.allows(&name)
    };
    ok.then_some(())
        .ok_or_else(|| format!("Element „{name}“ ist nicht erlaubt"))
}

/// Setzt eine Eigenschaft; ein Wert außerhalb des Bereichs ist ein Fehler, kein Absturz.
pub fn apply(pipeline: &gst::Pipeline, s: &Setting) -> Result<(), String> {
    let fail = |m: &str| format!("{}.{}: {m}", s.element, s.property);
    let element = pipeline
        .by_name(&s.element)
        .ok_or_else(|| fail("Element fehlt"))?;
    let spec = element
        .find_property(&s.property)
        .filter(|p| p.flags().contains(glib::ParamFlags::WRITABLE))
        .ok_or_else(|| fail("keine beschreibbare Eigenschaft"))?;
    // Text direkt setzen (kein Deuten von Anführungszeichen); alles andere über die GStreamer-Umwandlung.
    let value = if spec.value_type() == glib::Type::STRING {
        s.value.to_value()
    } else {
        glib::Value::deserialize(&s.value, spec.value_type())
            .map_err(|_| fail("Wert passt nicht zur Eigenschaft"))?
    };
    // Bereichsprüfung vor dem Setzen: GLib bricht bei ungültigen Werten sonst ab.
    let mut checked = value.clone();
    let changed = unsafe {
        glib::gobject_ffi::g_param_value_validate(
            glib::translate::ToGlibPtr::to_glib_none(&spec).0,
            glib::translate::ToGlibPtrMut::to_glib_none_mut(&mut checked).0,
        )
    };
    if changed != 0 {
        return Err(fail("Wert außerhalb des Bereichs"));
    }
    element.set_property_from_value(&s.property, &value);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::template::Template;
    use serde_json::json;

    fn checked(pipeline: &str, params: serde_json::Value) -> Checked {
        let v = json!({"id": "t", "label": "T", "kind": "source", "video": true, "pipeline": pipeline, "params": params});
        Template::from_json(&v.to_string())
            .unwrap()
            .check(&Allowlist::builtin())
            .unwrap()
    }

    #[test]
    fn builds_and_applies_settings() {
        gst::init().unwrap();
        let c = checked(
            "videotestsrc name=v ! textoverlay name=t ! identity name=omp_vout",
            json!([{"name": "pattern", "target": "v.pattern", "type": "enum", "values": ["ball"], "default": "ball"},
                   {"name": "text", "target": "t.text", "type": "string", "default": "a \"b\" ! filesink"}]),
        );
        let s = c.settings(&Default::default()).unwrap();
        let (p, violation) = build(&c, &s, &Allowlist::builtin()).unwrap();
        assert_eq!(
            p.by_name("t").unwrap().property::<String>("text"),
            "a \"b\" ! filesink"
        );
        let pattern = p.by_name("v").unwrap().property_value("pattern");
        assert_eq!(pattern.serialize().unwrap(), "ball");
        assert!(violation.lock().unwrap().is_none());
    }

    #[test]
    fn caps_filters_build_in_canonical_form() {
        gst::init().unwrap();
        for caps in [
            "video/x-raw,width=64,framerate=(fraction)25/1",
            "video/x-raw,format={UYVY,I420},width=[16,640]",
        ] {
            let c = checked(
                &format!("videotestsrc ! {caps} ! identity name=omp_vout"),
                json!([]),
            );
            build(&c, &[], &Allowlist::builtin()).unwrap_or_else(|e| panic!("{caps}: {e}"));
        }
    }

    #[test]
    fn out_of_range_value_is_an_error_not_a_crash() {
        gst::init().unwrap();
        let c = checked(
            "videotestsrc name=v ! identity name=omp_vout",
            json!([{"name": "x", "target": "v.horizontal-speed", "type": "number", "min": -1e12, "max": 1e12, "default": 1e11}]),
        );
        let s = c.settings(&Default::default()).unwrap();
        assert!(build(&c, &s, &Allowlist::builtin()).is_err());
    }

    #[test]
    fn element_added_later_inside_a_bin_is_stopped() {
        gst::init().unwrap();
        let c = checked("videotestsrc ! identity name=omp_vout", json!([]));
        let (p, violation) = build(&c, &[], &Allowlist::builtin()).unwrap();
        // Wie ein Bin, der zur Laufzeit selbst ein Element erzeugt.
        let bin = gst::Bin::new();
        let sink = gst::ElementFactory::make("fakesink").build().unwrap();
        p.add(&bin).unwrap();
        bin.add(&sink).unwrap();
        assert!(violation.lock().unwrap().is_none(), "fakesink ist erlaubt");
        let evil = gst::ElementFactory::make("filesrc").build().unwrap();
        bin.add(&evil).unwrap();
        assert!(
            violation
                .lock()
                .unwrap()
                .as_deref()
                .unwrap()
                .contains("filesrc")
        );
        assert!(evil.is_locked_state());
    }
}
