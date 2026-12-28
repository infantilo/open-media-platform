use std::io;
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd, RawFd};
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::{Duration, Instant};

use crate::{BLOCK, MAX_CHANNELS};

const SLOTS: u32 = 8;
const MAGIC: u32 = 0x4F4D_5031;
/// Kopf in u32-Worten: [0] magic, [1] Kanäle, [2] req, [3] done, [4] NaN-Zähler, [8..12] Eingangsfolge, [12..16] Ausgangsfolge.
const HEADER: usize = 1024;
const SLOT: usize = MAX_CHANNELS * BLOCK;
const WORDS: usize = HEADER + 2 * SLOTS as usize * SLOT;
const BYTES: usize = WORDS * 4;

/// Eingeblendeter gemeinsamer Speicher. Alle Zugriffe laufen über `AtomicU32`, weil die Gegenseite jederzeit schreiben darf.
pub struct Shm {
    ptr: *mut AtomicU32,
    fd: OwnedFd,
}

unsafe impl Send for Shm {}
unsafe impl Sync for Shm {}

impl Shm {
    pub fn create(channels: usize) -> io::Result<Self> {
        let fd = unsafe { libc::memfd_create(c"omp-plugin".as_ptr(), libc::MFD_CLOEXEC) };
        if fd < 0 {
            return Err(io::Error::last_os_error());
        }
        let fd = unsafe { OwnedFd::from_raw_fd(fd) };
        if unsafe { libc::ftruncate(fd.as_raw_fd(), BYTES as libc::off_t) } != 0 {
            return Err(io::Error::last_os_error());
        }
        let shm = Self::map(fd)?;
        shm.word(1).store(channels.clamp(1, MAX_CHANNELS) as u32, Ordering::Relaxed);
        shm.word(0).store(MAGIC, Ordering::Release);
        Ok(shm)
    }

    /// Worker-Seite: den geerbten Deskriptor einblenden.
    pub fn attach(fd: OwnedFd) -> io::Result<Self> {
        let mut st: libc::stat = unsafe { std::mem::zeroed() };
        if unsafe { libc::fstat(fd.as_raw_fd(), &mut st) } != 0 || (st.st_size as usize) < BYTES {
            return Err(io::Error::other("gemeinsamer Speicher zu klein"));
        }
        let shm = Self::map(fd)?;
        if shm.word(0).load(Ordering::Acquire) != MAGIC {
            return Err(io::Error::other("gemeinsamer Speicher unbekannt"));
        }
        Ok(shm)
    }

    fn map(fd: OwnedFd) -> io::Result<Self> {
        let ptr = unsafe { libc::mmap(std::ptr::null_mut(), BYTES, libc::PROT_READ | libc::PROT_WRITE, libc::MAP_SHARED, fd.as_raw_fd(), 0) };
        if ptr == libc::MAP_FAILED {
            return Err(io::Error::last_os_error());
        }
        Ok(Self { ptr: ptr.cast(), fd })
    }

    pub fn raw_fd(&self) -> RawFd {
        self.fd.as_raw_fd()
    }

    fn word(&self, i: usize) -> &AtomicU32 {
        assert!(i < WORDS);
        unsafe { &*self.ptr.add(i) }
    }

    pub fn channels(&self) -> usize {
        (self.word(1).load(Ordering::Relaxed) as usize).clamp(1, MAX_CHANNELS)
    }

    fn sample(&self, output: bool, seq: u32, channel: usize, n: usize) -> &AtomicU32 {
        let side = if output { SLOTS as usize * SLOT } else { 0 };
        self.word(HEADER + side + (seq % SLOTS) as usize * SLOT + channel * BLOCK + n)
    }

    fn write(&self, output: bool, seq: u32, block: &[Vec<f32>]) {
        for c in 0..self.channels() {
            for n in 0..BLOCK {
                let v = block.get(c).and_then(|b| b.get(n)).copied().unwrap_or(0.0);
                self.sample(output, seq, c, n).store(v.to_bits(), Ordering::Relaxed);
            }
        }
    }

    fn read(&self, output: bool, seq: u32, block: &mut [Vec<f32>]) -> u32 {
        let mut bad = 0;
        for c in 0..self.channels().min(block.len()) {
            for (n, dst) in block[c].iter_mut().enumerate().take(BLOCK) {
                let v = f32::from_bits(self.sample(output, seq, c, n).load(Ordering::Relaxed));
                *dst = if v.is_finite() {
                    v
                } else {
                    bad += 1;
                    0.0
                };
            }
        }
        bad
    }

    /// Node: Block `seq` (≥ 1, fortlaufend) abgeben.
    pub fn submit(&self, seq: u32, input: &[Vec<f32>]) {
        self.write(false, seq, input);
        self.word(8 + (seq % SLOTS) as usize).store(seq, Ordering::Release);
        self.word(2).store(seq, Ordering::Release);
        futex_wake(self.word(2));
    }

    /// Node: Ergebnis von `seq` abholen, höchstens `timeout` warten. `Some(n)`: n ungültige Werte ersetzt.
    pub fn collect(&self, seq: u32, out: &mut [Vec<f32>], timeout: Duration) -> Option<u32> {
        let slot = self.word(12 + (seq % SLOTS) as usize);
        let until = Instant::now() + timeout;
        loop {
            let done = self.word(3).load(Ordering::Acquire);
            if slot.load(Ordering::Acquire) == seq {
                return Some(self.read(true, seq, out));
            }
            let left = until.checked_duration_since(Instant::now())?;
            futex_wait(self.word(3), done, left);
        }
    }

    /// Worker: auf einen Auftrag nach `last` warten; liefert die neueste Folgenummer.
    pub fn wait_request(&self, last: u32, timeout: Duration) -> Option<u32> {
        let req = self.word(2).load(Ordering::Acquire);
        if req != last {
            return Some(req);
        }
        futex_wait(self.word(2), last, timeout);
        Some(self.word(2).load(Ordering::Acquire)).filter(|r| *r != last)
    }

    pub fn read_input(&self, seq: u32, block: &mut [Vec<f32>]) -> bool {
        if self.word(8 + (seq % SLOTS) as usize).load(Ordering::Acquire) != seq {
            return false;
        }
        self.read(false, seq, block);
        true
    }

    pub fn complete(&self, seq: u32, output: &[Vec<f32>]) {
        self.write(true, seq, output);
        self.word(12 + (seq % SLOTS) as usize).store(seq, Ordering::Release);
        self.word(3).store(seq, Ordering::Release);
        futex_wake(self.word(3));
    }
}

impl Drop for Shm {
    fn drop(&mut self) {
        unsafe { libc::munmap(self.ptr.cast(), BYTES) };
    }
}

fn futex_wait(word: &AtomicU32, expected: u32, timeout: Duration) {
    let ts = libc::timespec { tv_sec: timeout.as_secs() as libc::time_t, tv_nsec: timeout.subsec_nanos() as _ };
    unsafe { libc::syscall(libc::SYS_futex, word.as_ptr(), libc::FUTEX_WAIT, expected, &ts as *const libc::timespec) };
}

fn futex_wake(word: &AtomicU32) {
    unsafe { libc::syscall(libc::SYS_futex, word.as_ptr(), libc::FUTEX_WAKE, i32::MAX) };
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn round_trip_and_stale_sequence() {
        let node = Shm::create(2).unwrap();
        let worker = Shm::attach(node.fd.try_clone().unwrap()).unwrap();
        let block = vec![vec![0.25; BLOCK], vec![f32::NAN; BLOCK]];
        node.submit(1, &block);
        assert_eq!(worker.wait_request(0, Duration::from_millis(10)), Some(1));
        let mut got = vec![vec![0.0; BLOCK]; 2];
        assert!(worker.read_input(1, &mut got));
        assert!(!worker.read_input(5, &mut got));
        worker.complete(1, &block);
        assert_eq!(node.collect(1, &mut got, Duration::from_millis(10)), Some(BLOCK as u32));
        assert_eq!((got[0][0], got[1][0]), (0.25, 0.0));
        assert_eq!(node.collect(2, &mut got, Duration::from_millis(5)), None);
    }

    #[test]
    fn garbage_in_shared_memory_does_not_panic() {
        let node = Shm::create(12).unwrap();
        for i in 0..WORDS {
            node.word(i).store((i as u32).wrapping_mul(2_654_435_761) | 0x7f80_0000, Ordering::Relaxed);
        }
        let mut out = vec![vec![0.0; BLOCK]; 12];
        assert!(node.channels() <= MAX_CHANNELS);
        let _ = node.collect(7, &mut out, Duration::from_millis(1));
        assert!(out.iter().flatten().all(|v| v.is_finite()));
    }
}
