package com.rentflow.scanner.data.repository

import android.content.Context
import com.google.gson.GsonBuilder
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import retrofit2.Response
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

data class FlightcaseSeen(val observation: FlightcaseObservation, val status: String, val message: String = "")
data class FlightcaseDraft(val id: String, val owner: RfidOwner, val snapshot: FlightcaseSnapshot,
    val quantities: Map<String, String> = emptyMap(), val seen: List<FlightcaseSeen> = emptyList(),
    val labels: Map<String, String> = emptyMap(), val notes: String = "", val command: FlightcaseCheck? = null,
    val receipt: FlightcaseReport? = null, val error: String? = null,
    val resolving: Boolean = false, val resolution: FlightcaseResolution? = null)
data class FlightcasePage<T>(val items: List<T>, val page: Int, val total: Long)

@Singleton
class FlightcaseJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("flightcase_checks", Context.MODE_PRIVATE)
    private val gson = GsonBuilder().serializeNulls().create()
    val changes = MutableStateFlow(0L)
    private fun key(owner: RfidOwner): String = "current:" + java.security.MessageDigest.getInstance("SHA-256")
        .digest(gson.toJson(owner).toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    @Synchronized
    fun read(owner: RfidOwner): FlightcaseDraft? {
        prefs.getString(key(owner), null)?.let {
            return gson.fromJson(it, FlightcaseDraft::class.java).also { draft -> check(draft.owner == owner) { text(R.string.check_belongs_another_account) } }
        }
        val legacy = prefs.getString("current", null)?.let { gson.fromJson(it, FlightcaseDraft::class.java) } ?: return null
        if (legacy.owner != owner) return null
        check(prefs.edit().putString(key(owner), gson.toJson(legacy)).remove("current").commit()) { text(R.string.check_could_not_taken_over) }
        return legacy
    }
    @Synchronized
    fun save(value: FlightcaseDraft) {
        check(prefs.edit().putString(key(value.owner), gson.toJson(value)).commit()) { text(R.string.check_could_not_saved_on_device) }
        changes.value++
    }
    fun archives(): List<FlightcaseDraft> = prefs.all.filterKeys { it.startsWith("archive:") }.values.map { gson.fromJson(it as String, FlightcaseDraft::class.java) }
    fun archive(value: FlightcaseDraft) {
        check(prefs.edit().putString("archive:${value.id}", gson.toJson(value)).commit()) { text(R.string.check_could_not_archived) }
    }
}

@Singleton
class FlightcaseRepository @Inject constructor(private val api: FlightcaseApi, private val rfid: RfidApi,
    private val scope: LocationStockRepository, private val journal: FlightcaseJournal) {
    private val mutex = Mutex()
    val ownerChanges get() = scope.ownerChanges
    val changes get() = journal.changes
    suspend fun owner() = scope.owner()
    private suspend fun checkOwner(owner: RfidOwner) { check(scope.owner() == owner) { text(R.string.continue_check_with_original_account_server) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.flightcase_request_failed_http, code()))
        return body()?.data ?: error(text(R.string.incomplete_flightcase_response))
    }
    private fun <T> Response<ApiResponse<List<T>>>.page(requested: Int): FlightcasePage<T> {
        val rows = data(); val meta = body()?.meta ?: error(text(R.string.page_information_missing_2))
        require(meta.page == requested && meta.per_page == 50)
        val total = meta.total ?: if (requested == 1 && rows.isEmpty()) 0L else error(text(R.string.total_number_missing))
        val offset = (requested.toLong() - 1) * 50
        require(offset <= total && rows.size.toLong() == minOf(50L, total - offset)) { text(R.string.list_has_changed_load_it_again) }
        return FlightcasePage(rows, requested, total)
    }
    suspend fun list(query: String, page: Int): FlightcasePage<FlightcaseHeader> {
        val owner = owner(); require(page > 0)
        val result = api.list(page, search = query.trim(), owner = owner.account, server = RfidServer(owner.server)).page(page)
        checkOwner(owner); result.items.forEach { it.validate(owner.account.tenantId) }
        require(result.items.map { it.id }.distinct().size == result.items.size)
        return result
    }
    suspend fun restore(): FlightcaseDraft? = mutex.withLock { journal.read(owner())?.also { checkOwner(it.owner); it.snapshot.validate(it.owner.account.tenantId) } }
    suspend fun open(id: String? = null, barcode: String? = null): FlightcaseDraft = mutex.withLock {
        require((id == null) != (barcode == null))
        val owner = owner(); val prior = journal.read(owner())
        prior?.let { checkOwner(it.owner); check(it.command == null || it.receipt != null || it.resolution?.outcome == "cancelled") { text(R.string.confirm_open_check_first_or_ask) } }
        val snapshot = if (id != null) api.snapshot(id, owner.account, RfidServer(owner.server)).data()
            else api.resolve(barcode!!.trim(), owner.account, RfidServer(owner.server)).data()
        checkOwner(owner); snapshot.validate(owner.account.tenantId)
        require(if (id != null) snapshot.`case`.id == id else snapshot.`case`.barcode == barcode!!.trim())
        require(snapshot.`case`.is_active) { text(R.string.archived_flightcase_cannot_checked_again) }
        prior?.let(journal::archive)
        FlightcaseDraft(UUID.randomUUID().toString(), owner, snapshot, labels = snapshot.items.associate { it.equipment_id to it.name }).also(journal::save)
    }
    private suspend fun editable(id: String): FlightcaseDraft {
        val draft = journal.read(owner()) ?: error(text(R.string.open_flightcase)); checkOwner(draft.owner)
        check(draft.id == id && draft.command == null) { text(R.string.another_check_open_or_check_already) }
        return draft
    }
    suspend fun quantity(id: String, equipment: String, value: String): FlightcaseDraft = mutex.withLock {
        val current = editable(id)
        require(equipment in current.labels && value.length <= 10)
        current.copy(quantities = current.quantities + (equipment to value), error = null).also(journal::save)
    }
    suspend fun notes(id: String, value: String): FlightcaseDraft = mutex.withLock {
        val current = editable(id); require(value.toByteArray().size <= 2000) { text(R.string.note_too_long_no_more_than) }
        current.copy(notes = value).also(journal::save)
    }
    suspend fun observe(id: String, raw: String, isRfid: Boolean): FlightcaseDraft = mutex.withLock {
        val current = editable(id)
        val value = if (isRfid) canonicalEpc(raw) else raw.trim()
        require(value.isNotBlank() && value.toByteArray().size <= 255)
        val kind = if (isRfid) "rfid" else "barcode"
        if (current.seen.any { it.observation.kind == kind && it.observation.value == value }) return@withLock current
        require(current.seen.size < 1000) { text(R.string.no_more_than_1000_different_scans) }
        val matches = current.snapshot.items.filter { if (isRfid) it.rfid.rfid_tag == value else it.barcode.isNotBlank() && it.barcode == value }
        val known = matches.singleOrNull()
        val entry = FlightcaseSeen(FlightcaseObservation(kind, value, known?.equipment_id, if (isRfid) known?.rfid?.rfid_revision else null),
            if (known != null) "known" else if (matches.size > 1) "ambiguous" else "pending",
            if (matches.size > 1) text(R.string.several_matches_check_assignment) else if (known == null) text(R.string.not_checked_online_yet) else text(R.string.item_recognised_enter_quantity))
        current.copy(seen = current.seen + entry).also(journal::save)
    }
    /** Drops scans that only came from a neighbouring case; the packing list itself stays complete. */
    suspend fun dismiss(id: String, keys: Set<String>): FlightcaseDraft = mutex.withLock {
        val current = editable(id); val listed = current.snapshot.items.map { it.equipment_id }.toSet()
        val dropped = current.seen.filter { it.observation.key in keys }
        require(dropped.none { it.observation.equipment_id in listed }) { text(R.string.item_belongs_in_flightcase) }
        val seen = current.seen - dropped.toSet()
        val gone = dropped.mapNotNull { it.observation.equipment_id }.toSet() - seen.mapNotNull { it.observation.equipment_id }.toSet()
        current.copy(seen = seen, labels = current.labels - gone, quantities = current.quantities - gone, error = null).also(journal::save)
    }
    suspend fun resolveObservation(id: String, key: String): FlightcaseDraft = mutex.withLock {
        val current = editable(id); val row = current.seen.single { it.observation.key == key }
        val observed = row.observation
        val response = rfid.resolveDevice(observed.value, observed.kind, current.owner, current.snapshot.items.map { it.equipment_id }.toSet())
        checkOwner(current.owner)
        if (response.code() == 404) return@withLock current.copy(seen = current.seen.map { if (it.observation.key == key) it.copy(observation = it.observation.copy(equipment_id = null, rfid_revision = null), status = "unknown", message = text(R.string.code_not_assigned)) else it }).also(journal::save)
        val equipment = response.data(); requireUuid(equipment.id)
        val identity = if (observed.kind == "rfid") {
            val value = rfid.snapshot(equipment.id, current.owner.account, RfidServer(current.owner.server)).data()
            require(value.equipment_id == equipment.id && equipment.hasCode(observed.value, true) && (equipment.loan != null || value.rfid_tag == observed.value) && value.rfid_revision >= 0)
            value
        } else { require(equipment.hasCode(observed.value, false)); null }
        checkOwner(current.owner)
        require((current.labels.keys + equipment.id).size <= 500) { text(R.string.no_more_than_500_items_per) }
        current.copy(labels = current.labels + (equipment.id to equipment.title), seen = current.seen.map {
            if (it.observation.key == key) FlightcaseSeen(observed.copy(equipment_id = equipment.id, rfid_revision = identity?.rfid_revision), "known", text(R.string.item_recognised_enter_quantity)) else it
        }).also(journal::save)
    }
    suspend fun freeze(id: String): FlightcaseDraft = mutex.withLock {
        val current = editable(id)
        require(current.seen.all { it.status in listOf("known", "unknown") }) { text(R.string.clarify_unchecked_or_ambiguous_codes_online) }
        val equipment = (current.snapshot.items.map { it.equipment_id } + current.seen.mapNotNull { it.observation.equipment_id }).distinct()
        require(equipment.size <= 500)
        val measurements = equipment.map { eq ->
            val input = current.quantities[eq].orEmpty().trim()
            val quantity = if (input.isEmpty()) null else input.toLongOrNull()?.also { require(it in 0..1_000_000) { text(R.string.enter_quantity_between_0_1000000) } } ?: error(text(R.string.enter_whole_number))
            FlightcaseMeasured(eq, quantity)
        }
        val command = FlightcaseCheck(UUID.randomUUID().toString(), current.snapshot.`case`.revision, current.snapshot.sha256,
            measurements, current.seen.map { it.observation }, current.notes)
        current.copy(command = command).also(journal::save)
    }
    suspend fun submit(id: String): FlightcaseDraft = mutex.withLock {
        val current = journal.read(owner()) ?: error(text(R.string.open_check)); checkOwner(current.owner)
        require(current.id == id); current.receipt?.let { return@withLock current }
        val command = current.command ?: error(text(R.string.confirm_check_first))
        check(!current.resolving && current.resolution?.outcome != "cancelled") { text(R.string.continue_clarification_do_not_send_cancelled) }
        try {
            val response = api.check(current.snapshot.`case`.id, command, current.owner.account, RfidServer(current.owner.server))
            checkOwner(current.owner)
            val report = response.data(); report.validate(command, current.snapshot, current.owner.account)
            current.copy(receipt = report, error = null).also(journal::save)
        } catch (e: Exception) {
            journal.save(current.copy(error = if (e is java.io.IOException) text(R.string.server_not_reachable_check_stays_saved) else e.message))
            throw e
        }
    }
    suspend fun resolvePending(id: String): FlightcaseDraft = mutex.withLock {
        var current = journal.read(owner()) ?: error(text(R.string.open_check)); checkOwner(current.owner)
        require(current.id == id); val command = current.command ?: error(text(R.string.no_open_check))
        current.receipt?.let { return@withLock current }
        current = current.copy(resolving = true); journal.save(current)
        val proof = current.resolution ?: api.resolveOperation(command.operation_id,
            FlightcaseResolve(current.snapshot.`case`.id, "check", command), current.owner.account, RfidServer(current.owner.server)).data()
        checkOwner(current.owner); proof.validate(command, current.snapshot, current.owner.account)
        current.copy(resolution = proof, receipt = proof.receipt, resolving = false, error = null).also(journal::save)
    }
    suspend fun resume(id: String): FlightcaseDraft = mutex.withLock {
        val owner = owner()
        val archived = journal.archives().single { it.id == id && it.owner == owner }
        require(archived.command == null) { text(R.string.checks_that_were_sent_stay_unchanged) }
        archived.snapshot.validate(owner.account.tenantId)
        val prior = journal.read(owner())
        prior?.let { checkOwner(it.owner); check(it.command == null || it.receipt != null || it.resolution?.outcome == "cancelled") { text(R.string.confirm_open_check_first_or_ask) } }
        checkOwner(owner); prior?.let(journal::archive)
        archived.also(journal::save)
    }
    suspend fun archives(): List<FlightcaseDraft> = mutex.withLock {
        val owner = owner(); journal.archives().filter { it.owner == owner }.also { checkOwner(owner) }
    }
    suspend fun history(caseId: String, page: Int): FlightcasePage<FlightcaseReport> {
        val owner = owner(); val result = api.history(caseId, page, owner = owner.account, server = RfidServer(owner.server)).page(page)
        checkOwner(owner); result.items.forEach { it.validate(owner.account.tenantId, caseId) }
        require(result.items.map { it.id }.distinct().size == result.items.size)
        return result
    }
}
