package com.rentflow.scanner.data.db

import androidx.room.Entity
import androidx.room.Index
import androidx.room.PrimaryKey
import androidx.room.ColumnInfo
import com.google.gson.Gson
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.authFailure
import com.rentflow.scanner.i18n.text
import java.time.Instant
import com.rentflow.scanner.data.preferences.QueueOwner

@Entity(tableName = "pending_scans", indices = [Index(value = ["eventId"], unique = true)])
data class PendingScanEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0,
    val barcode: String,
    val scanType: String,
    val projectId: String?,
    val notes: String?,
    val timestamp: Long,
    val retryCount: Int = 0,
    val failed: Boolean = false,
    val userId: String,
    val deviceId: String,
    val tenantId: String? = null,
    val reviewReason: String? = null,
    val eventId: String? = null,
    val equipmentId: String? = null,
    val conditionRating: Int? = null,
    val conditionNotes: String? = null,
    @ColumnInfo(defaultValue = "1") val quantity: Int = 1,
    @ColumnInfo(defaultValue = "'serviceable'") val disposition: String = "serviceable",
    val canonicalPayload: String? = null,
    @ColumnInfo(defaultValue = "0") val acknowledged: Boolean = false,
    @ColumnInfo(defaultValue = "1") val attempted: Boolean = false,
)

/** Start of [PendingScanEntity.reviewReason] when the server itself decided against the booking. Stored and queried, so never translated. */
internal const val SERVER_REJECTED = "Vom Server abgelehnt"

internal fun PendingScanEntity.rejectedByServer(): Boolean =
    failed && attempted && !acknowledged && reviewReason?.startsWith(SERVER_REJECTED) == true

/** A stored reason in the current language of the app. */
internal fun shownReason(reason: String): String =
    if (reason.startsWith(SERVER_REJECTED)) text(R.string.rejected_by_server) + reason.removePrefix(SERVER_REJECTED) else reason

/**
 * Text to store for a refused request, or null when the same request may simply be repeated later.
 * Only an answer with the backend's own error code is a decision: the backend looks up the operation ID
 * before it validates stock, so such a refusal proves that no earlier attempt was booked.
 */
internal fun refusalReason(code: Int, body: String?): String? {
    if (code !in setOf(400, 403, 404, 409, 413, 422)) return null
    val failure = authFailure(code, body, "")
    return when {
        code == 403 -> text(R.string.no_permission_403_result_unclear_have)
        code == 413 || failure.code.isNullOrBlank() -> text(R.string.not_accepted_result_unclear_try_again, code)
        else -> "${SERVER_REJECTED} (${code}): ${failure.message.orEmpty().ifBlank { text(R.string.no_reason_given) }}"
    }
}

internal fun PendingScanEntity.canonicalEvent(): BulkScanEvent? = canonicalPayload?.let {
    Gson().fromJson(it, BulkScanEvent::class.java)
}

internal fun PendingScanEntity.owner(): QueueOwner? = tenantId?.takeIf { it.isNotBlank() }?.let { tenant ->
    userId.takeIf { it.isNotBlank() }?.let { QueueOwner(tenant, it) }
}

internal fun BulkScanEvent.toPendingScan(owner: QueueOwner? = null): PendingScanEntity = PendingScanEntity(
    barcode = barcode, scanType = action, projectId = project_id,
    notes = null, timestamp = Instant.parse(timestamp).toEpochMilli(),
    userId = owner?.userId.orEmpty(), tenantId = owner?.tenantId, deviceId = device_id, eventId = event_id,
    equipmentId = equipment_id, conditionRating = condition_rating,
    conditionNotes = condition_notes, quantity = quantity, disposition = disposition,
    canonicalPayload = Gson().toJson(this),
)

internal fun BulkScanEvent.requireSameOperation(proposed: BulkScanEvent) {
    // UI retries generate a new clock value; the first persisted timestamp wins.
    require(this == proposed.copy(timestamp = timestamp)) {
        text(R.string.booking_already_sent_with_other_data)
    }
}
