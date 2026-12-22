-- Pflegbare Liste der Workflow-Kategorien (vorher fest in der Oberfläche). Startwerte = die bisherigen.
CREATE TABLE IF NOT EXISTS workflow_categories (
    name     TEXT PRIMARY KEY,
    position INT  NOT NULL
);
INSERT INTO workflow_categories (name, position)
SELECT v.name, v.position
FROM (VALUES ('regieplatz', 1), ('input', 2), ('output', 3), ('audio', 4), ('video', 5), ('graphics', 6), ('data', 7), ('control', 8)) AS v(name, position)
WHERE NOT EXISTS (SELECT 1 FROM workflow_categories);
