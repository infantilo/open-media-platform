# nodes/

Rust-Workspace mit dem SDK (`omp-node-sdk`), der gemeinsamen Medienbibliothek
(`omp-mediaio`) und den Medien-Nodes. `mock/` (Go) ist ein Test-Node ohne echte
Medientechnik. Gebaut wird mit `make nodes`; welche Nodes im Katalog stehen,
legt `deploy/catalog.json` fest. Siehe `ARCHITECTURE.md` §4.1a, §5.

Eigenen Node-Typ bauen: `docs/entwicklung/NODE-TUTORIAL.md` (Schritt-für-Schritt,
verifiziert gegen eine echte laufende Dev-Umgebung).
