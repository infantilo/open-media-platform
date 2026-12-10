//! Sample-Blöcke nach ihrem **ersten** Index ansprechen.
//!
//! Das MXL-SDK adressiert einen Block über sein Ende: `openSamples`/`getSamples(index, n)` meinen die Samples
//! `[index − n, index)`. Wer den Anfang übergibt, legt den Ton um einen Block zu früh ab bzw. etikettiert ihn beim Lesen
//! um einen Block zu spät — zwischen eigenen Nodes hebt sich das auf, gegenüber fremden Medienfunktionen nicht (gemessen
//! 2026-12-10: 9,99 ms bei 480er-Blöcken). Deshalb rufen alle Nodes die SDK-Funktionen nur über diese Erweiterungen auf.

use std::time::Duration;

pub trait ReadBlock {
    /// Die `count` Samples ab `first`, wartet bis zu `timeout`.
    fn read_block(&self, first: u64, count: usize, timeout: Duration) -> mxl::Result<mxl::SamplesData<'_>>;
    /// Wie [`Self::read_block`], ohne zu warten.
    fn read_block_now(&self, first: u64, count: usize) -> mxl::Result<mxl::SamplesData<'_>>;
}

impl ReadBlock for mxl::SamplesReader {
    fn read_block(&self, first: u64, count: usize, timeout: Duration) -> mxl::Result<mxl::SamplesData<'_>> {
        self.get_samples(first + count as u64, count, timeout)
    }
    fn read_block_now(&self, first: u64, count: usize) -> mxl::Result<mxl::SamplesData<'_>> {
        self.get_samples_non_blocking(first + count as u64, count)
    }
}

pub trait WriteBlock {
    /// Öffnet die `count` Samples ab `first` zum Schreiben.
    fn open_block(&self, first: u64, count: usize) -> mxl::Result<mxl::SamplesWriteAccess<'_>>;
}

impl WriteBlock for mxl::SamplesWriter {
    fn open_block(&self, first: u64, count: usize) -> mxl::Result<mxl::SamplesWriteAccess<'_>> {
        self.open_samples(first + count as u64, count)
    }
}
