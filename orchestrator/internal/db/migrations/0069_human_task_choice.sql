-- Human Task mit Funktionswahl: die erledigende Person wählt Node, Methode/Parameter und Werte; die Wahl liegt am Task und
-- wird von einem nachfolgenden Node-Funktion-Schritt („aus Aufgabe übernehmen“) ausgeführt.
ALTER TABLE human_tasks ADD COLUMN IF NOT EXISTS choose_function BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE human_tasks ADD COLUMN IF NOT EXISTS choice JSONB;
