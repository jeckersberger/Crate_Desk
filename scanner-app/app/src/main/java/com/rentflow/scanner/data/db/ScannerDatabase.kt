package com.rentflow.scanner.data.db

import androidx.room.Database
import androidx.room.RoomDatabase
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase

@Database(entities = [PendingScanEntity::class, CachedAnswerEntity::class], version = 5, exportSchema = false)
abstract class ScannerDatabase : RoomDatabase() {
    abstract fun pendingScanDao(): PendingScanDao
    abstract fun cachedAnswerDao(): CachedAnswerDao

    companion object {
        val MIGRATION_4_5 = object : Migration(4, 5) {
            override fun migrate(db: SupportSQLiteDatabase) {
                // Only a new table; queued bookings are not touched.
                db.execSQL("CREATE TABLE IF NOT EXISTS cached_answers (scope TEXT NOT NULL, name TEXT NOT NULL, payload TEXT NOT NULL, savedAt INTEGER NOT NULL, PRIMARY KEY(scope, name))")
            }
        }
        val MIGRATION_3_4 = object : Migration(3, 4) {
            override fun migrate(db: SupportSQLiteDatabase) {
                // Historical unacknowledged rows may already have reached the authority.
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN attempted INTEGER NOT NULL DEFAULT 1")
            }
        }
        val MIGRATION_2_3 = object : Migration(2, 3) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN quantity INTEGER NOT NULL DEFAULT 1")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN disposition TEXT NOT NULL DEFAULT 'serviceable'")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN canonicalPayload TEXT")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN acknowledged INTEGER NOT NULL DEFAULT 0")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN tenantId TEXT")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN reviewReason TEXT")
                db.execSQL("UPDATE pending_scans SET failed = 1, reviewReason = 'Kontozuordnung fehlt. Nicht gesendet; manuelle Pruefung erforderlich.' WHERE tenantId IS NULL OR userId = ''")
                // Existing check-in ratings: OK=5, DAMAGED=2, DEFECTIVE=1.
                // Unknown legacy condition must not silently release damaged stock.
                db.execSQL("UPDATE pending_scans SET disposition = 'damaged' WHERE scanType IN ('in', 'checkin') AND (conditionRating IS NULL OR conditionRating != 5)")
            }
        }

        val MIGRATION_1_2 = object : Migration(1, 2) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN eventId TEXT")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN equipmentId TEXT")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN conditionRating INTEGER")
                db.execSQL("ALTER TABLE pending_scans ADD COLUMN conditionNotes TEXT")
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS index_pending_scans_eventId ON pending_scans(eventId)")
            }
        }
    }
}
