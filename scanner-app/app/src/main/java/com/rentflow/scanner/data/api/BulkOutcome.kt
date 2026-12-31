package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.preferences.QueueOwner

/** What the server decided about a single position of a batch. */
internal sealed interface PositionOutcome {
    data object Booked : PositionOutcome
    /** Not decided or not provable; the same event may be sent again. */
    data object Open : PositionOutcome
    data class Rejected(val message: String) : PositionOutcome
}

/**
 * Reads the outcome of every position, or null if the answer does not name exactly the events sent.
 * A booked position additionally needs its receipt, just like a completely booked batch.
 */
internal fun BulkSyncResponse?.outcomes(request: List<BulkScanEvent>, owner: QueueOwner): List<PositionOutcome>? {
    val results = this?.results ?: return null
    if (results.map { it.event_id } != request.map { it.event_id }) return null
    return request.zip(results) { event, result ->
        when (result.status) {
            "booked", "already_booked" ->
                if (BulkSyncResponse(1, 0, 1, events).acknowledges(listOf(event), owner)) PositionOutcome.Booked else PositionOutcome.Open
            "rejected" -> if (result.code.isNullOrBlank()) PositionOutcome.Open
                else PositionOutcome.Rejected(result.message.orEmpty().ifBlank { result.code })
            else -> PositionOutcome.Open
        }
    }
}
