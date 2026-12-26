//! Im Echtzeitteil wird kein Speicher angefordert (§3.1 Regel 6).

use std::alloc::{GlobalAlloc, Layout, System};
use std::sync::atomic::{AtomicUsize, Ordering::SeqCst};

use omp_reverb_dsp::BLOCK;
use omp_reverb_dsp::conv::{Convolver, Path, Switcher};

struct Counting;
static COUNT: AtomicUsize = AtomicUsize::new(0);

unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, l: Layout) -> *mut u8 {
        COUNT.fetch_add(1, SeqCst);
        // SAFETY: unverändert an den Systemallokator weitergereicht.
        unsafe { System.alloc(l) }
    }
    unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
        COUNT.fetch_add(1, SeqCst);
        // SAFETY: wie oben.
        unsafe { System.dealloc(p, l) }
    }
}

#[global_allocator]
static A: Counting = Counting;

#[test]
fn processing_does_not_allocate() {
    let make = || Box::new(Convolver::new(2, 2, &[Path { input: 0, output: 1, ir: vec![0.1; 5000], gain: 1.0 }]).unwrap());
    let mut sw = Switcher::new();
    assert!(sw.swap(make(), 0).is_ok());
    let next = make();
    let x = vec![0.5f32; BLOCK];
    let mut out = vec![vec![0.0; BLOCK]; 2];
    let _keep = sw.process(&[Some(&x), None], &mut out);
    let before = COUNT.load(SeqCst);
    let pending = sw.swap(next, 3);
    let mut retired = None;
    for _ in 0..10 {
        if let Some(r) = sw.process(&[Some(&x), None], &mut out) {
            retired = Some(r);
        }
    }
    let after = COUNT.load(SeqCst);
    assert!(pending.is_ok() && retired.is_some());
    assert_eq!(after, before);
}
