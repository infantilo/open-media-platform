// Package housekeeping räumt Tabellen auf, die sonst unbegrenzt wachsen
// würden (Nutzerauftrag 2026-10-01, zentral seit 2026-12-27: retention.go),
// und prüft den Zustand der Datenbank. JetStream-Streams begrenzen sich über
// MaxAge selbst. Die Läufe sind idempotent und ohne Leader-Gating sicher.
//
// Bewusst NICHT automatisch gelöscht (Nutzerdaten bzw. Betriebsstand):
// Workflows, Snapshots, Layouts, Assets, Prozess-Definitionen, Hosts,
// Katalog, Profile je Node-Typ, Instanzen.
package housekeeping
