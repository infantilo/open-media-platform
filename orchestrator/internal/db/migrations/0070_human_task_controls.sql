-- Human Task mit Funktionswahl: festgelegte Steuerziele ([{instanceId, params:[…]}]). Leer = freie Wahl einer Funktion.
ALTER TABLE human_tasks ADD COLUMN IF NOT EXISTS controls JSONB;
