package com.rentflow.scanner.data.api

import androidx.sqlite.db.SupportSQLiteDatabase
import com.rentflow.scanner.data.db.ScannerDatabase
import io.mockk.every
import io.mockk.mockk
import org.junit.Assert.*
import org.junit.Test

class QueueMigrationTest {
    @Test fun offlineCacheOnlyAddsItsOwnTableAndLeavesQueuedBookingsAlone() {
        val statements = mutableListOf<String>(); val db = mockk<SupportSQLiteDatabase>()
        every { db.execSQL(capture(statements)) } returns Unit
        ScannerDatabase.MIGRATION_4_5.migrate(db)
        assertEquals(4 to 5, ScannerDatabase.MIGRATION_4_5.startVersion to ScannerDatabase.MIGRATION_4_5.endVersion)
        assertTrue(statements.single().startsWith("CREATE TABLE IF NOT EXISTS cached_answers ("))
        assertFalse(statements.any { it.contains("pending_scans") })
    }
    @Test fun historicalUnacknowledgedOperationsAreConservativelyAttempted() {
        val statements = mutableListOf<String>(); val db = mockk<SupportSQLiteDatabase>()
        every { db.execSQL(capture(statements)) } returns Unit
        ScannerDatabase.MIGRATION_3_4.migrate(db)
        assertEquals(listOf("ALTER TABLE pending_scans ADD COLUMN attempted INTEGER NOT NULL DEFAULT 1"), statements)
    }
    @Test
    fun migrationAddsDefaultsWithoutRecreatingOrDeletingQueue() {
        val statements = mutableListOf<String>()
        val db = mockk<SupportSQLiteDatabase>()
        every { db.execSQL(capture(statements)) } returns Unit
        ScannerDatabase.MIGRATION_2_3.migrate(db)

        assertEquals(2, ScannerDatabase.MIGRATION_2_3.startVersion)
        assertEquals(3, ScannerDatabase.MIGRATION_2_3.endVersion)
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN quantity INTEGER NOT NULL DEFAULT 1"))
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN disposition TEXT NOT NULL DEFAULT 'serviceable'"))
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN canonicalPayload TEXT"))
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN acknowledged INTEGER NOT NULL DEFAULT 0"))
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN tenantId TEXT"))
        assertTrue(statements.contains("ALTER TABLE pending_scans ADD COLUMN reviewReason TEXT"))
        assertTrue(statements.any { it.contains("SET failed = 1, reviewReason =") && it.contains("tenantId IS NULL") })
        assertFalse(statements.any { it.contains("DROP ") || it.contains("DELETE ") || it.contains("eventId =") })
        assertTrue(statements.last().contains("conditionRating != 5"))
    }
}
