//! Raumhall-Rechenkern: partitionierte Faltung als Matrix `Eingang → Ausgang`
//! (docs/entwuerfe/ENTWURF-RAUMHALL.md §3/§4), Raumrechner und IR-Dateien.

pub mod conv;
pub mod ir;
pub mod layout;
pub mod room;

/// Abtastrate aller Tonwege der Plattform.
pub const RATE: u32 = 48_000;
/// Blocklänge (10 ms); zugleich Partitionslänge der Faltung.
pub const BLOCK: usize = 480;

/// Denormale Zahlen auf null setzen (nur für den rufenden Thread): ausklingende Hallfahnen
/// rechnen sonst um ein Vielfaches langsamer.
pub fn flush_denormals_to_zero() {
    #[cfg(target_arch = "x86_64")]
    // SAFETY: liest und schreibt nur das MXCSR des eigenen Threads (FZ = Bit 15, DAZ = Bit 6).
    unsafe {
        let mut csr: u32 = 0;
        std::arch::asm!("stmxcsr [{p}]", p = in(reg) &mut csr, options(nostack));
        csr |= 0x8040;
        std::arch::asm!("ldmxcsr [{p}]", p = in(reg) &csr, options(nostack, readonly));
    }
    #[cfg(target_arch = "aarch64")]
    // SAFETY: setzt nur das FZ-Bit (24) im FPCR des eigenen Threads.
    unsafe {
        let mut fpcr: u64;
        std::arch::asm!("mrs {v}, fpcr", v = out(reg) fpcr);
        fpcr |= 1 << 24;
        std::arch::asm!("msr fpcr, {v}", v = in(reg) fpcr);
    }
}
