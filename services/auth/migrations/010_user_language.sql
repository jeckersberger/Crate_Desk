-- Sprache der Oberfläche je Benutzer; leer heißt: noch nicht gewählt.
ALTER TABLE users ADD COLUMN language VARCHAR(10) NOT NULL DEFAULT '';
