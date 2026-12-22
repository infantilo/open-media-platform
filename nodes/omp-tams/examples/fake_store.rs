//! Entwicklungshilfe: der TAMS-Testserver als eigener Prozess (nur Arbeitsspeicher, keine Anmeldung, nur Loopback) für
//! Live-Prüfungen von Aufnahme, Wiedergabe und Replay ohne fremden Speicher.
//! `cargo run -p omp-tams --features testserver --example fake_store` gibt die Basisadresse aus und läuft bis Strg-C.

fn main() {
    let fake = omp_tams::testserver::Fake::start();
    println!("{}", fake.api());
    loop {
        std::thread::park();
    }
}
