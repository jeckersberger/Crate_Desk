-- Abschnitt einer Position (Mietgeräte, Verbrauchsmaterial, Personal …) und ihre Dauer.
-- unit_price gilt weiter je Einheit für die ganze Dauer; duration_rate ist der Preis je Tag
-- oder Stunde, wo er sich ohne Rest ergibt. category ist die Überschrift bei Mietgeräten
-- (Tontechnik, Licht …), contents der Inhalt eines Sets, je Zeile ein Teil. Ältere Positionen bleiben ohne Angaben.
ALTER TABLE invoice_items
    ADD COLUMN section TEXT NOT NULL DEFAULT '' CHECK (section IN ('', 'rental', 'consumable', 'staff', 'transport', 'other')),
    ADD COLUMN category TEXT NOT NULL DEFAULT '',
    ADD COLUMN contents TEXT NOT NULL DEFAULT '',
    ADD COLUMN duration NUMERIC(18,3) NOT NULL DEFAULT 0 CHECK (duration >= 0),
    ADD COLUMN duration_unit TEXT NOT NULL DEFAULT '',
    ADD COLUMN duration_rate BIGINT NOT NULL DEFAULT 0 CHECK (duration_rate >= 0);
ALTER TABLE quote_items
    ADD COLUMN section TEXT NOT NULL DEFAULT '' CHECK (section IN ('', 'rental', 'consumable', 'staff', 'transport', 'other')),
    ADD COLUMN category TEXT NOT NULL DEFAULT '',
    ADD COLUMN contents TEXT NOT NULL DEFAULT '',
    ADD COLUMN duration NUMERIC(18,3) NOT NULL DEFAULT 0 CHECK (duration >= 0),
    ADD COLUMN duration_unit TEXT NOT NULL DEFAULT '',
    ADD COLUMN duration_rate BIGINT NOT NULL DEFAULT 0 CHECK (duration_rate >= 0);
