# Entfernt aus einem pg_dumpall-Archiv alles, was die Rolle betrifft, mit der
# gerade wiederhergestellt wird. Ohne diesen Filter loescht psql zuerst alle
# Datenbanken und bricht danach mit "current user cannot be dropped" ab.
# Nur der Kopf bis zum ersten \connect wird gefiltert, nie Nutzdaten.
# Aufruf: awk -v role="cratedesk" -f backup-roles.awk
/^\\connect / { body = 1 }
!body && ($0 == "DROP ROLE IF EXISTS " role ";" || $0 == "DROP ROLE IF EXISTS \"" role "\";") { next }
!body && ($0 == "CREATE ROLE " role ";" || $0 == "CREATE ROLE \"" role "\";") { next }
!body && (index($0, "ALTER ROLE " role " WITH ") == 1 || index($0, "ALTER ROLE \"" role "\" WITH ") == 1) { next }
{ print }
