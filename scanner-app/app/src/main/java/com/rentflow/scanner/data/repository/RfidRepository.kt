package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import retrofit2.Response
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

/** [next] is the server page to continue with, null once every device was looked at. */
data class UntaggedDevices(val items: List<Equipment>, val next: Int?)
data class RfidVerified(val current: RfidSnapshot, val stillAssigned: Boolean)

@Singleton
class RfidRepository @Inject constructor(private val api: RfidApi, private val tokens: TokenManager,
    private val settings: SettingsDataStore, private val journal: RfidJournal) {
    private val mutex = Mutex()
    fun pending(): PendingRfid? = journal.read()
    suspend fun owner(): RfidOwner = RfidOwner(settings.serverUrl.first().trimEnd('/'),
        tokens.currentOwner() ?: error(text(R.string.sign_in)))
    private suspend fun checkOwner(expected: RfidOwner) {
        check(owner() == expected) { text(R.string.server_or_account_changed_use_original) }
    }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (code() == 404) throw IdentifierNotFound()
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.server_request_failed, code()))
        return body()?.data ?: error(text(R.string.incomplete_server_response))
    }
    suspend fun resolve(identifier: String, kind: String): Equipment {
        val owner = owner()
        val dto = api.resolveDevice(identifier, kind, owner).data()
        checkOwner(owner)
        if (kind == "rfid") check(dto.hasCode(canonicalEpc(identifier), true)) { text(R.string.rfid_response_does_not_match_tag) }
        return dto.toEquipment()
    }
    suspend fun list(query: String, page: Int): List<Equipment> = fetch(owner(), query, page, PAGE).map { it.toEquipment() }
    /**
     * The server cannot filter by tag, so its pages are searched here until a screenful is found.
     * The list is ordered by creation, assigning a tag therefore never shifts the pages behind it.
     */
    suspend fun untagged(query: String, from: Int = 1): UntaggedDevices {
        val owner = owner()
        val found = mutableListOf<Equipment>()
        var page = from
        repeat(PAGES_PER_SEARCH) {
            val items = fetch(owner, query, page, LARGE_PAGE)
            found += items.filter { it.rfid_tag.isNullOrBlank() && it.loan == null && it.is_active != false && it.status != "retired" }.map { it.toEquipment() }
            if (items.size < LARGE_PAGE) return UntaggedDevices(found, null)
            page++
            if (found.size >= SCREENFUL) return UntaggedDevices(found, page)
        }
        return UntaggedDevices(found, page)
    }
    private suspend fun fetch(owner: RfidOwner, query: String, page: Int, size: Int): List<EquipmentDto> {
        checkOwner(owner)
        val response = if (query.isBlank()) api.equipment(page, size, owner.account, RfidServer(owner.server))
            else api.search(query.trim(), page, size, owner.account, RfidServer(owner.server))
        val result = response.data()
        checkOwner(owner)
        return result
    }
    suspend fun select(equipment: Equipment): RfidSelection {
        equipment.loan?.let { error(text(R.string.loaned_device_keeps_tag, it.partner)) }
        val owner = owner()
        val snapshot = snapshot(owner, equipment.id)
        checkOwner(owner)
        return RfidSelection(owner, snapshot, equipment.name)
    }
    private suspend fun snapshot(owner: RfidOwner, id: String): RfidSnapshot {
        checkOwner(owner)
        val snapshot = api.snapshot(id, owner.account, RfidServer(owner.server)).data()
        check(snapshot.equipment_id == id && snapshot.rfid_revision >= 0 && snapshot.rfid_revision < Long.MAX_VALUE)
        UUID.fromString(snapshot.equipment_id)
        return snapshot
    }
    suspend fun confirm(selection: RfidSelection, epc: String?, reason: String): RfidVerified = mutex.withLock {
        check(journal.read() == null) { text(R.string.clarify_previous_assignment_first) }
        checkOwner(selection.owner)
        val cleanReason = reason.trim()
        require(cleanReason.isNotEmpty() && cleanReason.toByteArray(Charsets.UTF_8).size <= 2000) { text(R.string.enter_reason_no_more_than_2000) }
        // Online preflight. Never enqueue a new command while offline.
        check(snapshot(selection.owner, selection.snapshot.equipment_id) == selection.snapshot) { text(R.string.assignment_has_changed_load_device_again) }
        val command = RfidCommand(UUID.randomUUID().toString(), if (epc == null) "unbind" else "bind",
            selection.snapshot.rfid_revision, cleanReason, epc?.let(::canonicalEpc))
        val pending = PendingRfid(selection, command, attempted = false)
        journal.save(pending) // Must be durable before the first request can leave the device.
        execute(pending)
    }
    suspend fun retry(): RfidVerified = mutex.withLock { execute(journal.read() ?: error(text(R.string.no_open_assignment))) }
    suspend fun dismissRejected() = mutex.withLock {
        val pending = journal.read() ?: return@withLock
        checkOwner(pending.selection.owner)
        check(pending.rejected) { text(R.string.result_assignment_unclear_check_same_assignment) }
        journal.clear()
    }
    private suspend fun execute(original: PendingRfid): RfidVerified {
        val selection = original.selection
        checkOwner(selection.owner)
        check(!original.rejected) { text(R.string.assignment_rejected_load_current_state_decide) }
        var pending = original
        if (pending.receipt == null) {
            // Missing marker in an older journal is conservatively uncertain.
            val firstAttempt = pending.attempted == false
            pending = pending.copy(attempted = true)
            journal.save(pending) // Crash after this point may mean the server committed.
            val response = api.command(selection.snapshot.equipment_id, pending.command,
                selection.owner.account, RfidServer(selection.owner.server))
            if (firstAttempt && response.code() in listOf(400, 403, 404, 409, 422)) {
                journal.save(pending.copy(rejected = true))
            }
            val receipt = response.data()
            receipt.validate(pending.command, selection.snapshot, selection.owner.account)
            pending = pending.copy(receipt = receipt)
            journal.save(pending)
        }
        checkOwner(selection.owner)
        val current = snapshot(selection.owner, selection.snapshot.equipment_id)
        val epc = current.rfid_tag
        if (epc != null) {
            val resolved = api.resolveDevice(epc, "rfid", selection.owner, setOf(current.equipment_id)).data()
            check(resolved.id == current.equipment_id && resolved.rfid_tag == epc) { text(R.string.current_rfid_lookup_does_not_match) }
        }
        checkOwner(selection.owner)
        val stillAssigned = current == pending.receipt!!.after
        journal.clear()
        return RfidVerified(current, stillAssigned)
    }
    private companion object { const val PAGE = 50; const val LARGE_PAGE = 100; const val SCREENFUL = 20; const val PAGES_PER_SEARCH = 10 }
}
