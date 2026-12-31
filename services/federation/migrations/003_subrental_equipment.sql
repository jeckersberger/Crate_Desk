-- Welches eigene Gerät die Zumietung ergänzt. NULL bei freiem Material.
-- Das Gerät gehört dem Inventardienst, deshalb ohne Fremdschlüssel.
ALTER TABLE federation_requests ADD COLUMN equipment_id UUID;
