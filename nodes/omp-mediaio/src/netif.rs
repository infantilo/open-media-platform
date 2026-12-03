//! Netzkarte je Empfangsweg (ARCHITECTURE §39.3, Kapitel 115.3a): Multicast-Beitritt auf einer bestimmten Karte und ihr
//! Zustand für BCP-008 `linkStatus`. Ohne Angabe bleibt alles wie bisher.

use gstreamer as gst;
use gst::prelude::*;
use std::path::Path;

/// Setzt `multicast-iface` auf alle `udpsrc` der Pipeline mit diesem Port. Wirkt nur bei Multicast; bei Unicast
/// bestimmt weiter die Routingtabelle die Karte. Vor dem Start der Pipeline aufrufen.
pub fn set_receive_iface(pipeline: &gst::Pipeline, port: u16, iface: &str) -> Result<(), String> {
    let mut found = false;
    for e in pipeline.children() {
        if e.factory().is_some_and(|f| f.name() == "udpsrc") && e.property::<i32>("port") == i32::from(port) {
            e.set_property("multicast-iface", iface);
            found = true;
        }
    }
    found.then_some(()).ok_or_else(|| format!("Netzkarte {iface}: kein udpsrc mit Port {port} gefunden"))
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Links {
    AllUp,
    SomeDown,
    AllDown,
}

/// Zustand der genannten Karten aus `<sys>/<karte>/operstate` (üblich `/sys/class/net`). `unknown` gilt als oben
/// (so melden Loopback und manche virtuelle Karten). Eine fehlende Karte gilt als unten. Zweiter Wert: die unteren Karten.
pub fn link_status(sys: &Path, ifaces: &[String]) -> (Links, Vec<String>) {
    let mut names: Vec<&String> = ifaces.iter().collect();
    names.sort();
    names.dedup();
    let down: Vec<String> = names
        .iter()
        .filter(|n| !std::fs::read_to_string(sys.join(n).join("operstate")).is_ok_and(|s| matches!(s.trim(), "up" | "unknown")))
        .map(|n| n.to_string())
        .collect();
    let links = if down.is_empty() {
        Links::AllUp
    } else if down.len() == names.len() {
        Links::AllDown
    } else {
        Links::SomeDown
    };
    (links, down)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn link_status_from_fake_sys() {
        let dir = std::env::temp_dir().join(format!("omp-netif-{}", std::process::id()));
        for (n, s) in [("a", "up\n"), ("b", "down\n"), ("lo", "unknown\n")] {
            std::fs::create_dir_all(dir.join(n)).unwrap();
            std::fs::write(dir.join(n).join("operstate"), s).unwrap();
        }
        let v = |x: &[&str]| link_status(&dir, &x.iter().map(|s| s.to_string()).collect::<Vec<_>>());
        assert_eq!(v(&[]).0, Links::AllUp);
        assert_eq!(v(&["a", "lo"]).0, Links::AllUp);
        assert_eq!(v(&["a", "b"]), (Links::SomeDown, vec!["b".to_string()]));
        assert_eq!(v(&["b", "fehlt"]).0, Links::AllDown);
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn iface_is_set_on_matching_source() {
        gst::init().unwrap();
        let p = gst::Pipeline::new();
        let s = gst::ElementFactory::make("udpsrc").property("port", 52990i32).build().unwrap();
        p.add(&s).unwrap();
        set_receive_iface(&p, 52990, "lo").unwrap();
        assert_eq!(s.property::<Option<String>>("multicast-iface").as_deref(), Some("lo"));
        assert!(set_receive_iface(&p, 52991, "lo").is_err());
    }
}
