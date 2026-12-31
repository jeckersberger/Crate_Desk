-- Der Stundensatz wird wie alle Beträge in Cent geführt. Die bisherige Oberfläche
-- hat ganze Euro gespeichert; solche Werte (1 bis 500) werden einmalig umgerechnet.
UPDATE crew_members SET hourly_rate = hourly_rate * 100 WHERE hourly_rate BETWEEN 1 AND 500;
