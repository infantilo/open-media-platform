# Herkunft

Laufzeitteil (`libDF/src/lib.rs`, `libDF/src/tract.rs`) von DeepFilterNet, <https://github.com/Rikorose/DeepFilterNet>,
Fassung `7b14b895fe7fc42cab72b4a4c1e49c982bd6404b`, Autor Hendrik Schröter. Lizenz: MIT oder Apache-2.0 (Dateien hier).

Übernommen, weil crates.io nur einen Stand von 2022 führt und Git-Quellen im Projekt gesperrt sind (`deny.toml`).

Änderungen: Trainings-, C-, Wasm- und Werkzeugteile samt ihrer Merkmale entfernt, eingebettetes Standardmodell entfernt
(die Modelldatei wird zur Laufzeit geladen). Ebenso das Testmodul in `lib.rs`. Angepasst an die aufgelösten Fassungen: `ndarray` 0.16,
`symbol_table` → `symbols`, tract 0.22 statt 0.21 (RUSTSEC-2026-0217),
`rust-ini` 0.18 (ohne CC0-Abhängigkeit). Sonst unverändert.
