//! TSL-UMD-Protokoll V3.1, V4.0 und V5.0 (Dokument „TSL UMD Protocol“, Stand 19.09.2009): reine Paketbildung.
//!
//! * V3.1: 18 Byte je Anzeige (Kopf = Adresse 0…126 + 0x80, Steuerbyte, 16 ASCII-Zeichen 0x20…0x7E).
//! * V4.0: V3.1 + Prüfsumme + VBC (Unterversion 0, 2 Byte XDATA) + Farben je Anzeigeseite.
//! * V5.0: 16-Bit-Felder little-endian, mehrere Anzeigen je Paket (höchstens 2048 Byte); auf TCP mit DLE/STX-Rahmen.
//!
//! Abweichung/Auslegung: Das Dokument nennt für die Helligkeit in V3.1 eine Bit-Zuordnung, die V4.0 (Bit 5 = höchstwertig)
//! widerspricht; verwendet wird die V4.0-Lesart. 0 und 3 (aus/voll) sind in beiden gleich.

/// Farbe einer Tally-Lampe (2-Bit-Werte aus V4.0/V5.0).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
#[allow(dead_code)] // vollständige Wertetabelle der Norm; gesendet wird bisher nur Aus und Rot
pub enum Colour {
    Off = 0,
    Red = 1,
    Green = 2,
    Amber = 3,
}

/// Zustand einer Anzeige.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Display {
    pub index: u16,
    pub text: String,
    /// linke Lampe, Schrift-Tally, rechte Lampe
    pub lh: Colour,
    pub txt: Colour,
    pub rh: Colour,
    /// 0…3
    pub brightness: u8,
}

pub const V31_MAX_ADDRESS: u16 = 126;
pub const V5_MAX_PACKET: usize = 2048;
const DLE: u8 = 0xFE;
const STX: u8 = 0x02;

/// Auf den ASCII-Vorrat 0x20…0x7E abbilden (Umlaute umschreiben, Rest „?“).
pub fn ascii(text: &str) -> String {
    let mut out = String::new();
    for c in text.chars() {
        match c {
            ' '..='~' => out.push(c),
            'ä' => out.push_str("ae"),
            'ö' => out.push_str("oe"),
            'ü' => out.push_str("ue"),
            'Ä' => out.push_str("Ae"),
            'Ö' => out.push_str("Oe"),
            'Ü' => out.push_str("Ue"),
            'ß' => out.push_str("ss"),
            _ => out.push('?'),
        }
    }
    out
}

/// V3.1-Paket. `None`, wenn die Adresse außerhalb von 0…126 liegt. Die vier V3.1-Tallys sind Ein/Aus: Tally 1 ist an,
/// sobald irgendeine Lampe leuchtet.
pub fn v31(d: &Display) -> Option<Vec<u8>> {
    if d.index > V31_MAX_ADDRESS {
        return None;
    }
    let mut p = Vec::with_capacity(18);
    p.push(0x80 + d.index as u8);
    let on = d.lh != Colour::Off || d.txt != Colour::Off || d.rh != Colour::Off;
    p.push(u8::from(on) | (d.brightness.min(3) << 4));
    let mut text = ascii(&d.text).into_bytes();
    text.resize(16, b' ');
    p.extend_from_slice(&text);
    Some(p)
}

/// V4.0-Paket: V3.1 + CHKSUM + VBC + XDATA (beide Anzeigeseiten gleich).
pub fn v40(d: &Display) -> Option<Vec<u8>> {
    let mut p = v31(d)?;
    let sum: u32 = p.iter().map(|b| u32::from(*b)).sum();
    // Zweierkomplement der Summe, modulo 128
    p.push((sum.wrapping_neg() % 128) as u8);
    p.push(0x02);
    let x = ((d.lh as u8) << 4) | ((d.txt as u8) << 2) | d.rh as u8;
    p.extend_from_slice(&[x, x]);
    Some(p)
}

/// V5.0-Pakete für einen Bildschirm; verteilt die Anzeigen auf Pakete bis 2048 Byte. Texte mit Nicht-ASCII-Zeichen
/// werden als UTF-16LE gesendet (FLAGS Bit 0), dann für das ganze Paket.
pub fn v50(screen: u16, displays: &[Display]) -> Vec<Vec<u8>> {
    let wide = displays.iter().any(|d| !d.text.is_ascii());
    let encode = |t: &str| -> Vec<u8> {
        if wide {
            t.encode_utf16().take(256).flat_map(u16::to_le_bytes).collect()
        } else {
            t.bytes().take(512).collect()
        }
    };
    let mut packets = Vec::new();
    let mut body: Vec<u8> = Vec::new();
    let flush = |body: &mut Vec<u8>, packets: &mut Vec<Vec<u8>>| {
        if body.is_empty() {
            return;
        }
        let mut p = Vec::with_capacity(body.len() + 6);
        // PBC zählt alles nach sich selbst: VER, FLAGS, SCREEN, DMSG…
        p.extend_from_slice(&((body.len() + 4) as u16).to_le_bytes());
        p.push(0);
        p.push(u8::from(wide));
        p.extend_from_slice(&screen.to_le_bytes());
        p.append(body);
        packets.push(p);
    };
    for d in displays {
        let text = encode(&d.text);
        let control: u16 = d.rh as u16 | ((d.txt as u16) << 2) | ((d.lh as u16) << 4) | (u16::from(d.brightness.min(3)) << 6);
        if 6 + body.len() + 6 + text.len() > V5_MAX_PACKET {
            flush(&mut body, &mut packets);
        }
        body.extend_from_slice(&d.index.to_le_bytes());
        body.extend_from_slice(&control.to_le_bytes());
        body.extend_from_slice(&(text.len() as u16).to_le_bytes());
        body.extend_from_slice(&text);
    }
    flush(&mut body, &mut packets);
    packets
}

/// Rahmen für Byte-Ströme (TCP): DLE/STX, jedes DLE im Paket verdoppelt.
pub fn wrap_stream(packet: &[u8]) -> Vec<u8> {
    let mut out = vec![DLE, STX];
    for &b in packet {
        out.push(b);
        if b == DLE {
            out.push(DLE);
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn d(index: u16, text: &str, c: Colour) -> Display {
        Display { index, text: text.to_string(), lh: c, txt: c, rh: c, brightness: 3 }
    }

    #[test]
    fn v31_layout() {
        let p = v31(&d(5, "CAM 1", Colour::Red)).unwrap();
        assert_eq!(p.len(), 18);
        assert_eq!(p[0], 0x85);
        assert_eq!(p[1], 0b0011_0001);
        assert_eq!(&p[2..], b"CAM 1           ");
        assert_eq!(v31(&d(5, "x", Colour::Off)).unwrap()[1], 0b0011_0000);
        assert!(v31(&d(127, "x", Colour::Off)).is_none());
    }

    #[test]
    fn v31_text_is_printable_ascii_and_cut_at_16() {
        let p = v31(&d(0, "Büro\n123456789012345", Colour::Off)).unwrap();
        assert_eq!(&p[2..], b"Buero?1234567890");
    }

    #[test]
    fn v40_checksum_vbc_and_colours() {
        let p = v40(&d(1, "A", Colour::Amber)).unwrap();
        assert_eq!(p.len(), 22);
        let sum: u32 = p[..18].iter().map(|b| u32::from(*b)).sum();
        assert_eq!((sum + u32::from(p[18])) % 128, 0, "Zweierkomplement modulo 128");
        assert!(p[18] < 128);
        assert_eq!(p[19], 0x02, "Unterversion 0, 2 Byte XDATA");
        assert_eq!(&p[20..], &[0b11_11_11, 0b11_11_11]);
    }

    #[test]
    fn v50_layout_little_endian() {
        let mut one = d(0x0102, "AB", Colour::Off);
        one.lh = Colour::Red;
        one.rh = Colour::Green;
        let p = &v50(7, &[one])[0];
        assert_eq!(
            p,
            &vec![
                12, 0, // PBC
                0, 0, // VER, FLAGS
                7, 0, // SCREEN
                0x02, 0x01, // INDEX
                0b11_01_00_10, 0, // CONTROL: Helligkeit 3, LH rot, Text aus, RH grün
                2, 0, // LENGTH
                b'A', b'B',
            ]
        );
    }

    #[test]
    fn v50_unicode_sets_flag() {
        let p = &v50(0, &[d(0, "Ä", Colour::Off)])[0];
        assert_eq!(p[3], 1);
        assert_eq!(&p[10..], &[2, 0, 0xC4, 0x00]);
    }

    #[test]
    fn v50_splits_at_2048_bytes() {
        let many: Vec<Display> = (0..300).map(|i| d(i, "0123456789", Colour::Off)).collect();
        let packets = v50(0, &many);
        assert!(packets.len() > 1);
        assert!(packets.iter().all(|p| p.len() <= V5_MAX_PACKET));
        assert!(packets.iter().all(|p| u16::from_le_bytes([p[0], p[1]]) as usize == p.len() - 2));
        let total: usize = packets.iter().map(|p| (p.len() - 6) / 16).sum();
        assert_eq!(total, 300);
    }

    #[test]
    fn stream_wrapper_stuffs_dle() {
        assert_eq!(wrap_stream(&[1, 0xFE, 2]), vec![0xFE, 0x02, 1, 0xFE, 0xFE, 2]);
    }
}
