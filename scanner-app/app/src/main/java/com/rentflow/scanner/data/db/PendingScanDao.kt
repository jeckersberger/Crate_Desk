package com.rentflow.scanner.data.db

import androidx.room.*
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.flow.Flow
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.preferences.QueueOwner
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.flow.buffer

@Dao
interface PendingScanDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insert(scan: PendingScanEntity): Long

    @Query("SELECT * FROM pending_scans WHERE failed = 0 AND acknowledged = 0 AND tenantId = :tenantId AND userId = :userId ORDER BY timestamp ASC")
    suspend fun getPending(tenantId: String, userId: String): List<PendingScanEntity>
    @Query("SELECT * FROM pending_scans WHERE acknowledged = 0 AND tenantId = :tenantId AND userId = :userId")
    suspend fun getUnacknowledged(tenantId: String, userId: String): List<PendingScanEntity>

    /** Bookings that are still to be sent, and those the server confirmed after an answer from [savedAt]. */
    @Query("SELECT * FROM pending_scans WHERE failed = 0 AND (acknowledged = 0 OR timestamp > :savedAt) AND tenantId = :tenantId AND userId = :userId ORDER BY timestamp ASC")
    suspend fun getSince(tenantId: String, userId: String, savedAt: Long): List<PendingScanEntity>

    @Query("SELECT * FROM pending_scans WHERE acknowledged = 0 AND tenantId = :tenantId AND userId = :userId ORDER BY timestamp DESC")
    fun observeAll(tenantId: String, userId: String): Flow<List<PendingScanEntity>>

    @Query("SELECT COUNT(*) FROM pending_scans WHERE acknowledged = 0 AND tenantId = :tenantId AND userId = :userId")
    fun observePendingCount(tenantId: String, userId: String): Flow<Int>

    @Query("SELECT COUNT(*) FROM pending_scans WHERE acknowledged = 0 AND (tenantId IS NULL OR tenantId = '' OR userId = '')")
    fun observeUnownedCount(): Flow<Int>

    @Query("UPDATE pending_scans SET retryCount = retryCount + 1 WHERE id = :id")
    suspend fun incrementRetry(id: Long)

    @Query("UPDATE pending_scans SET retryCount = retryCount + 1, failed = 1, reviewReason = :reason WHERE id = :id")
    suspend fun markFailed(id: Long, reason: String)

    /** Removes only entries that never left the device or that the server has definitively refused. */
    @Query("DELETE FROM pending_scans WHERE id = :id AND acknowledged = 0 AND (attempted = 0 OR (failed = 1 AND reviewReason LIKE '$SERVER_REJECTED%')) AND tenantId = :tenantId AND userId = :userId")
    suspend fun deleteById(id: Long, tenantId: String, userId: String): Int

    @Query("UPDATE pending_scans SET attempted = 1 WHERE id = :id AND tenantId = :tenantId AND userId = :userId")
    suspend fun markAttempted(id: Long, tenantId: String, userId: String): Int

    @Query("UPDATE pending_scans SET failed = 0, retryCount = 0, reviewReason = NULL WHERE id = :id AND acknowledged = 0 AND tenantId = :tenantId AND userId = :userId")
    suspend fun resetRetry(id: Long, tenantId: String, userId: String)

    @Query("SELECT * FROM pending_scans WHERE eventId = :eventId AND tenantId = :tenantId AND userId = :userId LIMIT 1")
    suspend fun getByEventId(eventId: String, tenantId: String, userId: String): PendingScanEntity?

    @Query("SELECT * FROM pending_scans WHERE id = :id LIMIT 1")
    suspend fun getById(id: Long): PendingScanEntity?

    @Query("UPDATE pending_scans SET acknowledged = 1 WHERE eventId IN (:eventIds) AND tenantId = :tenantId AND userId = :userId")
    suspend fun acknowledge(eventIds: List<String>, tenantId: String, userId: String)

    @Query("UPDATE pending_scans SET eventId = :eventId, equipmentId = :equipmentId, canonicalPayload = :payload WHERE id = :id AND canonicalPayload IS NULL")
    suspend fun storeCanonical(id: Long, eventId: String, equipmentId: String?, payload: String)

    @Query("UPDATE pending_scans SET failed = 1, reviewReason = 'Kontozuordnung fehlt. Nicht gesendet; manuelle Prüfung erforderlich.' WHERE acknowledged = 0 AND (tenantId IS NULL OR tenantId = '' OR userId = '')")
    suspend fun markUnownedForReview()

    @Transaction
    suspend fun stageBookings(events: List<BulkScanEvent>, owner: QueueOwner): List<PendingScanEntity> = events.map { event ->
        insert(event.toPendingScan(owner))
        val saved = requireNotNull(getByEventId(event.event_id, owner.tenantId, owner.userId)) { text(R.string.booking_belongs_another_account_or_needs) }
        val canonical = saved.canonicalEvent()
            ?: throw IllegalStateException(text(R.string.booking_already_exists_retry_it_under))
        canonical.requireSameOperation(event)
        saved
    }

    @Transaction
    suspend fun freezeLegacy(scan: PendingScanEntity, event: BulkScanEvent, owner: QueueOwner): PendingScanEntity {
        val current = requireNotNull(getById(scan.id)) { text(R.string.pending_scan_removed) }
        require(current.owner() == owner) { text(R.string.scan_belongs_another_account) }
        if (current.canonicalPayload == null) {
            storeCanonical(scan.id, event.event_id, event.equipment_id,
                requireNotNull(event.toPendingScan().canonicalPayload))
        }
        return requireNotNull(getById(scan.id))
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
internal fun PendingScanDao.observeForOwner(owners: Flow<QueueOwner?>): Flow<List<PendingScanEntity>> =
    owners.flatMapLatest { owner ->
        if (owner == null) flowOf(emptyList())
        else observeAll(owner.tenantId, owner.userId).onStart { emit(emptyList()) }
    }.buffer(0)

@OptIn(ExperimentalCoroutinesApi::class)
internal fun PendingScanDao.observeCountForOwner(owners: Flow<QueueOwner?>): Flow<Int> =
    owners.flatMapLatest { owner ->
        if (owner == null) flowOf(0)
        else observePendingCount(owner.tenantId, owner.userId).onStart { emit(0) }
    }.buffer(0)
