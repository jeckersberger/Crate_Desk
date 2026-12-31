package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.requireSameOperation
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class BookingProtocolRepository @Inject constructor(private val workspaces: BookingWorkspaceJournal,
    private val journal: BookingProtocolJournal, private val dao: PendingScanDao,
    private val recovery: BookingRecovery, private val api: BookingProtocolApi) {
    private val mutex = Mutex()
    val changes get() = journal.changes
    suspend fun protocols(): List<BookingProtocol> = mutex.withLock {
        val scope = recovery.owner(); discover(scope); check(recovery.owner() == scope)
        journal.all().filter { it.owner == scope }
    }
    suspend fun finalize(kind: String, session: String): BookingProtocol = mutex.withLock {
        val scope = recovery.owner(); discover(scope)
        val saved = journal.all().singleOrNull { it.key == protocolKey(scope, kind, session) } ?: error(text(R.string.saved_booking_missing))
        val result = submit(saved)
        check(result.receipt != null) { result.error ?: text(R.string.handover_record_not_confirmed_yet) }
        result
    }
    suspend fun retryPending(): List<BookingProtocol> = mutex.withLock {
        val scope = recovery.owner(); discover(scope)
        journal.all().filter { it.owner == scope && it.receipt == null }.forEach { submit(it) }
        check(recovery.owner() == scope) { text(R.string.account_or_server_changed) }
        journal.all().filter { it.owner == scope }
    }
    private suspend fun submit(saved: BookingProtocol): BookingProtocol {
        check(recovery.owner() == saved.owner) { text(R.string.continue_record_with_original_account_server) }
        if (saved.receipt != null) return saved
        var pending = saved
        return try {
            if (pending.request == null) {
                val workspace = sources(saved.owner).singleOrNull { it.kind == saved.kind && it.sessionId == saved.originalSession }
                    ?: error(text(R.string.original_booking_data_missing))
                require(workspace.frozenIds.isNotEmpty() && workspace.frozenIds.distinct().size == workspace.frozenIds.size) { text(R.string.original_booking_receipts_missing_record_cannot) }
                val events = workspace.frozenIds.map { id ->
                    val row = dao.getByEventId(id, saved.owner.account.tenantId, saved.owner.account.userId)
                    check(row?.acknowledged == true) { text(R.string.confirm_all_original_bookings_first_record) }
                    val event = requireNotNull(row.canonicalEvent()) { text(R.string.original_booking_content_missing) }
                    check(event.action == saved.kind && event.event_id == id && event.server_url == saved.owner.server && !event.equipment_id.isNullOrBlank()) { text(R.string.booking_receipt_does_not_match_booking) }
                    workspace.events?.singleOrNull { it.event_id == id }?.requireSameOperation(event)
                    event
                }
                workspace.events?.let { check(it.map { e -> e.event_id }.toSet() == workspace.frozenIds.toSet()) }
                val project = workspace.state.getAsJsonObject("selectedProject")["id"].asString
                check(events.all { it.project_id == project && it.quantity > 0 })
                workspace.signature?.let(::signatureDigest)
                pending = saved.copy(events = events, request = FinalizeBookingRequest(saved.kind, project,
                    events.map { persistedScanEventId(saved.owner.account.tenantId, it.event_id) }, workspace.signature))
                journal.save(pending) // Freeze ID, event order and exact signature before HTTP.
            }
            val request = requireNotNull(pending.request)
            check(recovery.owner() == saved.owner) { text(R.string.account_or_server_changed) }
            val response = api.finalize(pending.remoteSession, request, saved.owner.account, RfidServer(saved.owner.server))
            check(recovery.owner() == saved.owner) { text(R.string.account_or_server_changed_check_saved) }
            check(response.code() == 200 || response.code() == 201) { text(R.string.booking_confirmed_record_still_open_http, response.code()) }
            val receipt = requireNotNull(response.body()?.data) { text(R.string.record_receipt_missing) }
            receipt.verifyProtocol(pending)
            pending.copy(receipt = receipt.toString(), error = null).also(journal::save)
        } catch (e: CancellationException) { throw e }
        catch (e: Exception) { pending.copy(error = e.message ?: text(R.string.record_still_open)).also(journal::save) }
    }
    private fun sources(owner: RfidOwner): List<BookingWorkspace> = synchronized(workspaces) {
        (workspaces.archives() + listOfNotNull(workspaces.read("checkout"), workspaces.read("checkin")))
            .filter { it.owner == owner && !it.withoutBooking && (it.finished || it.frozenIds.isNotEmpty()) }
            .distinctBy { it.kind to it.sessionId }
    }
    private fun discover(owner: RfidOwner) {
        val prior = journal.all().map { it.key }.toSet()
        sources(owner).forEach { workspace ->
            val key = protocolKey(owner, workspace.kind, workspace.sessionId)
            if (key !in prior) {
                val remote = runCatching { UUID.fromString(workspace.sessionId).toString() }
                    .getOrElse { UUID.nameUUIDFromBytes("protocol:$key".toByteArray(Charsets.UTF_8)).toString() }
                journal.save(BookingProtocol(key, owner, workspace.kind, workspace.sessionId, remote,
                    workspace.state.getAsJsonObject("selectedProject")?.get("name")?.takeUnless { it.isJsonNull }?.asString))
            }
        }
    }
}
