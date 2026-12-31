package com.rentflow.scanner.worker

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.BulkSyncRequest
import com.rentflow.scanner.data.api.acknowledges
import com.rentflow.scanner.data.api.validateLocationSelector
import com.rentflow.scanner.data.api.ScannerApi
import com.rentflow.scanner.data.api.RfidServer
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.refusalReason
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import com.rentflow.scanner.data.preferences.TokenManager
import javax.inject.Inject
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import java.util.concurrent.TimeUnit
import java.time.Instant
import java.util.UUID

internal fun PendingScanEntity.toBulkEvent(equipmentIdOverride: String? = null): BulkScanEvent {
    canonicalEvent()?.let { return it }
    val action = when (scanType) {
        "in" -> "checkin"
        "out" -> "checkout"
        "inventory" -> "inventory_scan"
        else -> scanType
    }
    val stableId = eventId ?: UUID.nameUUIDFromBytes(
        "legacy:$id:$timestamp:$deviceId".toByteArray(Charsets.UTF_8)
    ).toString()
    return BulkScanEvent(
        event_id = stableId,
        device_id = deviceId,
        barcode = barcode,
        action = action,
        timestamp = Instant.ofEpochMilli(timestamp).toString(),
        equipment_id = equipmentIdOverride ?: equipmentId,
        project_id = projectId,
        condition_rating = conditionRating,
        condition_notes = conditionNotes ?: notes,
        quantity = quantity,
        disposition = disposition,
    )
}

@HiltWorker
class SyncWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted params: WorkerParameters,
    private val pendingSync: PendingScanSync,
    private val preparation: OfflinePreparation,
) : CoroutineWorker(context, params) {

    override suspend fun doWork(): Result {
        if (pendingSync.sync()) return Result.retry()
        preparation.run()
        return Result.success()
    }

    companion object {
        fun enqueue(context: Context) {
            // Bewusst ohne Netzbedingung: Android zählt nur geprüften Internetzugang als Netz. Im WLAN
            // ohne Internet ist der eigene Server trotzdem erreichbar.
            val request = OneTimeWorkRequestBuilder<SyncWorker>()
                .setBackoffCriteria(BackoffPolicy.LINEAR, 30, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                "sync_scans",
                ExistingWorkPolicy.REPLACE,
                request,
            )
        }
    }
}

/** Shared worker engine keeps authentication checks testable without Android WorkManager. */
class PendingScanSync @Inject constructor(
    private val scannerApi: ScannerApi,
    private val pendingScanDao: PendingScanDao,
    private val tokenManager: TokenManager,
) {
    suspend fun sync(): Boolean {
        pendingScanDao.markUnownedForReview()
        val owner = tokenManager.currentOwner() ?: return false
        val pending = pendingScanDao.getPending(owner.tenantId, owner.userId)
        if (pending.isEmpty()) return false

        var retryNeeded = false
        for (scan in pending) {
            if (tokenManager.currentOwner() != owner) return false
            try {
                var equipmentId = scan.equipmentId
                if (scan.canonicalPayload == null && equipmentId == null && scan.scanType in listOf("in", "out", "checkin", "checkout")) {
                    val resolve = scannerApi.resolveBarcode(scan.barcode, owner)
                    equipmentId = resolve.body()?.data?.equipment?.id
                    if (resolve.code() == 404 || resolve.body()?.data?.found == false) {
                        pendingScanDao.markFailed(scan.id, text(R.string.no_device_found_code_not_booked))
                        continue
                    }
                    if (resolve.code() == 409) {
                        pendingScanDao.markFailed(scan.id, text(R.string.code_shared_not_booked))
                        continue
                    }
                    if (!resolve.isSuccessful || equipmentId == null) {
                        pendingScanDao.incrementRetry(scan.id)
                        retryNeeded = true
                        continue
                    }
                }
                val frozen = pendingScanDao.freezeLegacy(scan, scan.toBulkEvent(equipmentId), owner)
                if (frozen.acknowledged) continue
                val event = frozen.toBulkEvent()
                event.validateLocationSelector()
                check(pendingScanDao.markAttempted(frozen.id, owner.tenantId, owner.userId) == 1)
                val response = scannerApi.syncOffline(BulkSyncRequest(listOf(event)), owner, event.server_url?.let(::RfidServer))
                val result = response.body()?.data
                if (response.isSuccessful && result.acknowledges(listOf(event), owner)) {
                    pendingScanDao.acknowledge(listOf(event.event_id), owner.tenantId, owner.userId)
                } else {
                    val reason = refusalReason(response.code(), response.errorBody()?.string())
                    if (reason != null) {
                        // Keep refused events visible for a decision; continue with the others.
                        pendingScanDao.markFailed(scan.id, reason)
                    } else {
                        pendingScanDao.incrementRetry(scan.id)
                        retryNeeded = true
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                pendingScanDao.incrementRetry(scan.id)
                retryNeeded = true
            }
        }
        return retryNeeded
    }

}
