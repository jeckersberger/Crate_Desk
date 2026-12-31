package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.BulkSyncRequest
import com.rentflow.scanner.data.api.ScannerApi
import com.rentflow.scanner.data.api.RfidServer
import com.rentflow.scanner.data.api.PositionOutcome
import com.rentflow.scanner.data.api.acknowledges
import com.rentflow.scanner.data.api.outcomes
import com.rentflow.scanner.data.api.validateLocationSelector
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.db.SERVER_REJECTED
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.refusalReason
import com.rentflow.scanner.data.db.shownReason
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.preferences.QueueOwner
import javax.inject.Inject

/** Saves the exact request before HTTP, including receipts for acknowledged IDs. */
class BookingQueue @Inject constructor(
    private val scannerApi: ScannerApi,
    private val pendingScanDao: PendingScanDao,
    private val tokenManager: TokenManager,
) {
    suspend fun submit(events: List<BulkScanEvent>, expectedOwner: QueueOwner? = tokenManager.currentOwner()): Result<BookingOutcome> {
        val owner = tokenManager.currentOwner() ?: return Result.failure(IllegalStateException(text(R.string.sign_in_required_booking_not_sent)))
        if (owner != expectedOwner) return Result.failure(IllegalStateException(text(R.string.account_changed_booking_not_sent)))
        val saved = try {
            require(events.isNotEmpty()) { text(R.string.no_item_scanned) }
            require(events.map { it.event_id }.distinct().size == events.size) { text(R.string.item_scanned_twice) }
            events.forEach {
                it.validateLocationSelector()
                require(it.quantity > 0) { text(R.string.quantity_must_positive) }
                require(!it.equipment_id.isNullOrBlank()) { text(R.string.item_missing) }
                require(it.action != "checkout" || !it.project_id.isNullOrBlank()) { text(R.string.project_issue_missing) }
            }
            pendingScanDao.stageBookings(events, owner)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            return Result.failure(e)
        }
        if (tokenManager.currentOwner() != owner) return Result.failure(IllegalStateException(text(R.string.account_changed_booking_stays_saved_in)))
        if (saved.all { it.acknowledged }) return Result.success(BookingOutcome.CONFIRMED)
        if (saved.any { it.failed }) {
            return Result.failure(IllegalStateException(text(R.string.booking_already_rejected_check_pending_scans)))
        }
        val pending = saved.filterNot { it.acknowledged }
        val canonical = pending.map { requireNotNull(it.canonicalEvent()) }
        if (canonical.any { if (it.action == "checkin") it.disposition !in setOf("serviceable", "damaged") else it.disposition.isNotEmpty() }) {
            val reason = text(R.string.invalid_condition_booking_check_saved_booking)
            pending.forEach { pendingScanDao.markFailed(it.id, reason) }
            return Result.failure(IllegalStateException(reason))
        }
        // A batch refused as a whole says nothing about its positions (older servers may even have booked
        // some of them), so each one is then settled with its own stable ID.
        val results = send(pending, owner) ?: pending.flatMap { send(listOf(it), owner).orEmpty() }
        val reasons = results.filterIsInstance<Sent.Refused>().map { shownReason(it.reason) }
        return when {
            reasons.isNotEmpty() -> refused(reasons.size, pending.size, reasons.distinct())
            Sent.Unclear in results -> Result.success(BookingOutcome.QUEUED)
            else -> Result.success(BookingOutcome.CONFIRMED)
        }
    }

    private sealed interface Sent {
        data object Confirmed : Sent
        data object Unclear : Sent
        data class Refused(val reason: String) : Sent
    }

    private fun refused(count: Int, total: Int, reasons: List<String>): Result<BookingOutcome> = Result.failure(IllegalStateException(
        text(R.string.items_not_booked_they_stay_visible, count, total, reasons.joinToString(" "))))

    /** Outcome per row, or null if a batch was refused without an answer for each position. */
    private suspend fun send(rows: List<PendingScanEntity>, owner: QueueOwner): List<Sent>? {
        val events = rows.map { requireNotNull(it.canonicalEvent()) }
        val response = try {
            val servers = events.map { it.server_url }.distinct()
            require(servers.size == 1) { text(R.string.check_bookings_different_servers_separately) }
            check(tokenManager.currentOwner() == owner) { text(R.string.account_changed) }
            rows.forEach { check(pendingScanDao.markAttempted(it.id, owner.tenantId, owner.userId) == 1) }
            scannerApi.syncOffline(BulkSyncRequest(events), owner, servers.single()?.let(::RfidServer))
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return rows.map { Sent.Unclear }
        }
        if (response.isSuccessful) {
            val answer = response.body()?.data
            if (answer.acknowledges(events, owner)) {
                pendingScanDao.acknowledge(events.map { it.event_id }, owner.tenantId, owner.userId)
                return rows.map { Sent.Confirmed }
            }
            val outcomes = answer.outcomes(events, owner) ?: return rows.map { Sent.Unclear }
            return rows.zip(events).zip(outcomes) { (row, event), outcome -> store(row, event.event_id, outcome, owner) }
        }
        val reason = refusalReason(response.code(), response.errorBody()?.string()) ?: return rows.map { Sent.Unclear }
        val row = rows.singleOrNull() ?: return null
        pendingScanDao.markFailed(row.id, reason)
        return listOf(Sent.Refused(reason))
    }

    private suspend fun store(row: PendingScanEntity, eventId: String, outcome: PositionOutcome, owner: QueueOwner): Sent = when (outcome) {
        PositionOutcome.Booked -> Sent.Confirmed.also { pendingScanDao.acknowledge(listOf(eventId), owner.tenantId, owner.userId) }
        PositionOutcome.Open -> Sent.Unclear
        is PositionOutcome.Rejected -> Sent.Refused("$SERVER_REJECTED: ${outcome.message}").also { pendingScanDao.markFailed(row.id, it.reason) }
    }
}
