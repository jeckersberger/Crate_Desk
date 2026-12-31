package com.rentflow.scanner.data.repository

import android.content.Context
import com.google.gson.GsonBuilder
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import retrofit2.Response
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

data class PendingCountCommand(val command: CountCommand, val receipt: CountReceipt? = null,
    val attempted: Boolean = false, val rejected: Boolean = false, val resolution: CountResolution? = null, val needsResolution: Boolean = false)
data class PendingCountStart(val owner: RfidOwner, val command: CountCreate, val locations: List<StockLocation>, val receipt: CountReceipt? = null,
    val attempted: Boolean = false, val rejected: Boolean = false, val resolution: CountResolution? = null, val needsResolution: Boolean = false)
data class CountWorkspace(val owner: RfidOwner, val detail: CountDetail, val locations: List<StockLocation>,
    val pending: List<PendingCountCommand> = emptyList(), val proofs: List<CountReceipt> = emptyList(), val capture: CountCapture? = null,
    val resolutions: List<CountResolution>? = null) {
    fun projectedLines(): List<CountLine> = detail.lines.map { line ->
        pending.lastOrNull { it.command.equipment_id == line.equipment_id && it.command.location_id == line.location_id }?.command?.let {
            line.copy(measured_available = it.measured_available, measured_blocked = it.measured_blocked)
        } ?: line
    }
}
@Singleton
class CountJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("stock_counts", Context.MODE_PRIVATE)
    val changes = kotlinx.coroutines.flow.MutableStateFlow(0L)
    private val gson = GsonBuilder().serializeNulls().create()
    fun read(): CountWorkspace? = prefs.getString("workspace", null)?.let { gson.fromJson(it, CountWorkspace::class.java) }
    private fun cacheKey(owner: RfidOwner, id: String) = "cache:" + java.security.MessageDigest.getInstance("SHA-256").digest((owner.server + ":" + owner.account.tenantId + ":" + owner.account.userId + ":" + id).toByteArray()).joinToString("") { "%02x".format(it) }
    fun cached(owner: RfidOwner, id: String): CountWorkspace? = prefs.getString(cacheKey(owner, id), null)?.let { gson.fromJson(it, CountWorkspace::class.java) }
    fun save(workspace: CountWorkspace) {
        check(prefs.edit().putString("workspace", gson.toJson(workspace)).putString(cacheKey(workspace.owner, workspace.detail.check.id), gson.toJson(workspace)).commit()) { text(R.string.count_could_not_saved_on_device) }; changes.value++
    }
    fun start(): PendingCountStart? = prefs.getString("start", null)?.let { gson.fromJson(it, PendingCountStart::class.java) }
    fun saveStart(start: PendingCountStart) { check(prefs.edit().putString("start", gson.toJson(start)).commit()) }
    fun saveResolution(resolution: CountResolution) { check(prefs.edit().putString("resolution:" + resolution.operation_id, gson.toJson(resolution)).commit()) }
    fun clearStart() { check(prefs.edit().remove("start").commit()) }
}
@Singleton
class StockCountRepository @Inject constructor(private val api: StockCountApi, private val rfid: RfidApi,
    private val stock: LocationStockRepository, private val journal: CountJournal) {
    private val mutex = Mutex()
    val changes get() = journal.changes
    val ownerChanges get() = stock.ownerChanges
    private suspend fun owner(expected: RfidOwner) { check(stock.owner() == expected) { text(R.string.sign_in_with_original_server_user) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.count_failed, code()))
        return body()?.data ?: error(text(R.string.incomplete_count_response))
    }
    suspend fun restore(): CountWorkspace? = mutex.withLock { journal.read()?.also { owner(it.owner) } }
    suspend fun pendingStart(): PendingCountStart? = journal.start()?.also { owner(it.owner) }
    suspend fun selectionOwner(): RfidOwner = stock.owner()
    suspend fun searchArticles(query: String, page: Int, expectedOwner: RfidOwner): com.rentflow.scanner.ui.inventory.CountArticlePage {
        require(page > 0); owner(expectedOwner)
        val response = rfid.countEquipment(query.trim().takeIf { it.isNotEmpty() }, page, owner = expectedOwner.account, server = RfidServer(expectedOwner.server))
        if (!response.isSuccessful) throw authFailure(response.code(), response.errorBody()?.string(), text(R.string.item_search_failed, response.code()))
        val body = response.body() ?: error(text(R.string.incomplete_item_list))
        val meta = body.meta
        val rows = body.data ?: if (page == 1 && (meta.total == null || meta.total == 0L)) emptyList() else error(text(R.string.item_data_missing))
        require(meta.page == page && meta.per_page == 50) { text(R.string.invalid_item_page) }
        val total = meta.total ?: if (page == 1 && rows.isEmpty()) 0L else error(text(R.string.total_number_items_missing))
        val offset = (page.toLong() - 1) * 50
        require(total >= 0 && offset <= total && rows.size.toLong() == minOf(50L, total - offset)) { text(R.string.item_list_has_changed_search_again) }
        require(rows.map { it.id }.distinct().size == rows.size); rows.forEach { requireUuid(it.id); require(it.tenant_id == expectedOwner.account.tenantId) { text(R.string.item_belongs_another_company) } }
        owner(expectedOwner)
        return com.rentflow.scanner.ui.inventory.CountArticlePage(expectedOwner, rows.filter { !it.loan }.map { EquipmentDto(it.id, it.barcode, it.name) }, page, total)
    }
    suspend fun catalog(): List<StockLocation> = stock.catalog()
    suspend fun start(locations: List<String?>, notes: String, equipmentIds: List<String>? = null, expectedOwner: RfidOwner? = null): CountWorkspace = mutex.withLock {
        val command = CountCreate(UUID.randomUUID().toString(), locations.toList(), notes, equipmentIds?.toList())
        command.validateScope()
        check(journal.start() == null) { text(R.string.check_open_start_again_first) }
        val scope = stock.owner(); expectedOwner?.let { require(it == scope) { text(R.string.server_or_account_changed_choose_scope) } }
        journal.read()?.let { owner(it.owner); check(it.pending.isEmpty()) { text(R.string.synchronise_open_counts_first) } }
        val catalog = stock.catalog(); owner(scope)
        require(locations.all { id -> id == null || catalog.any { it.id == id } })
        journal.saveStart(PendingCountStart(scope, command, catalog))
        executeStart()
    }
    suspend fun retryStart(): CountWorkspace = mutex.withLock { executeStart() }
    suspend fun discardRejectedStart() { resolveStart() }
    private suspend fun executeStart(): CountWorkspace {
        var start = journal.start() ?: error(text(R.string.no_open_start)); owner(start.owner)
        check(start.resolution?.outcome != "cancelled") { text(R.string.start_already_cancelled_finish_clarification) }
        check(!start.rejected && !start.needsResolution) { text(R.string.start_rejected_close_rejection_correct_scope) }
        if (start.receipt == null) {
            val first = !start.attempted
            start = start.copy(attempted = true); journal.saveStart(start)
            val response = api.create(start.command, start.owner.account, RfidServer(start.owner.server))
            if (first && response.code() in listOf(400, 403, 404, 409, 422)) journal.saveStart(start.copy(rejected = true))
            val receipt = response.data()
            receipt.validateCreate(start.command, start.owner.account)
            start = start.copy(receipt = receipt); journal.saveStart(start)
        }
        val accepted = start.receipt!!
        accepted.validateCreate(start.command, start.owner.account)
        owner(start.owner)
        val detail = api.detail(start.receipt!!.count_id, start.owner.account, RfidServer(start.owner.server)).data()
        detail.validateCreated(start.command, accepted, start.owner.account)
        owner(start.owner)
        return CountWorkspace(start.owner, detail, start.locations, proofs = listOf(start.receipt!!)).also { journal.save(it); journal.clearStart() }
    }
    suspend fun list(): List<CountHeader> {
        val scope = stock.owner(); val result = mutableListOf<CountHeader>(); var page = 1
        while (true) {
            owner(scope)
            val response = api.list(page, owner = scope.account, server = RfidServer(scope.server))
            val rows = response.data(); val meta = response.body()?.meta ?: error(text(R.string.page_information_missing_2))
            rows.forEach { requireUuid(it.id); require(it.revision > 0 && it.status in listOf("in_progress", "completed", "cancelled")) }
            require(meta.page == page && meta.per_page > 0 && rows.all { it.tenant_id == scope.account.tenantId })
            result.addAll(rows)
            val total = meta.total ?: if (page == 1 && rows.isEmpty()) 0 else error(text(R.string.total_number_missing))
            require(result.size.toLong() <= total && result.map { it.id }.distinct().size == result.size)
            if (result.size.toLong() == total) break
            require(rows.isNotEmpty()); page++; require(page <= 10000)
        }
        owner(scope); return result
    }
    suspend fun open(id: String): CountWorkspace = mutex.withLock {
        val scope = stock.owner(); val old = journal.read()
        if (old != null) { owner(old.owner); check(old.pending.isEmpty() || old.detail.check.id == id) { text(R.string.synchronise_open_counts_first) } }
        if (old?.detail?.check?.id == id) return@withLock old
        journal.cached(scope, id)?.let { cached -> owner(cached.owner); require(cached.detail.check.id == id); journal.save(cached); return@withLock cached }
        val locations = stock.catalog(); owner(scope)
        val detail = api.detail(id, scope.account, RfidServer(scope.server)).data()
        require(detail.check.id == id && detail.check.tenant_id == scope.account.tenantId)
        owner(scope)
        CountWorkspace(scope, detail, locations).also(journal::save)
    }
    suspend fun measure(key: String, available: Long, blocked: Long, notes: String = ""): CountWorkspace = mutex.withLock {
        val current = journal.read() ?: error(text(R.string.open_count)); owner(current.owner)
        require(current.detail.check.status == "in_progress")
        check(current.pending.all { it.command.action == "measure" && !it.rejected && !it.needsResolution }) { text(R.string.clarify_open_approval_or_conflict_first) }
        require(available in 0..Int.MAX_VALUE.toLong() && blocked in 0..Int.MAX_VALUE.toLong())
        val line = current.detail.lines.single { it.key == key }
        val command = CountCommand(UUID.randomUUID().toString(), "measure", current.detail.check.revision + current.pending.size,
            line.equipment_id, line.location_id, available, blocked, notes)
        current.copy(pending = current.pending + PendingCountCommand(command), capture = current.captureState.copy(
            drafts = current.captureState.drafts + (key to CountDraft(available.toString(), blocked.toString(), command.operation_id)))).also(journal::save)
    }
    suspend fun management(action: String, equipmentId: String? = null, reason: String = ""): CountWorkspace = mutex.withLock {
        val current = journal.read() ?: error(text(R.string.open_count)); owner(current.owner)
        require(current.detail.check.status == "in_progress" && current.pending.isEmpty()) { text(R.string.send_all_counts_first) }
        require(action in listOf("include_equipment", "recount_equipment", "complete", "cancel"))
        if (action == "complete") {
            require(current.captureState.observations.all { it.status in listOf("identified", "excluded") }) { text(R.string.clarify_unclear_rfid_scans_first) }
            require(current.captureState.drafts.all { (key, draft) -> current.detail.lines.any { it.key == key && it.measured_available?.toString() == draft.available && it.measured_blocked?.toString() == draft.blocked } }) { text(R.string.save_send_entered_quantities_first) }
        }
        if (action == "complete") require(current.detail.lines.all { it.measured_available != null && it.measured_blocked != null }) { text(R.string.count_all_lines_first) }
        if (action in listOf("complete", "cancel")) require(reason.trim().isNotEmpty()) { text(R.string.reason_required) }
        if (action in listOf("include_equipment", "recount_equipment")) requireUuid(equipmentId ?: error(text(R.string.item_required)))
        val command = CountCommand(UUID.randomUUID().toString(), action, current.detail.check.revision, equipment_id = equipmentId, reason = reason.trim())
        current.copy(pending = listOf(PendingCountCommand(command))).also(journal::save)
    }
    suspend fun discardRejected(): CountWorkspace = resolvePending()
    suspend fun resolvePending(): CountWorkspace = mutex.withLock {
        var current = journal.read() ?: error(text(R.string.open_count)); owner(current.owner)
        val next = current.pending.firstOrNull() ?: error(text(R.string.no_open_request))
        current = current.copy(pending = listOf(next.copy(needsResolution = true)) + current.pending.drop(1)); journal.save(current)
        val request = CountResolveRequest(current.detail.check.id, GsonBuilder().serializeNulls().create().toJsonTree(next.command).asJsonObject)
        val proof = next.resolution ?: api.resolveOperation(next.command.operation_id, request, current.owner.account, RfidServer(current.owner.server)).data()
        owner(current.owner); proof.validate(request, current.owner.account)
        proof.receipt?.validate(next.command, current.detail, current.owner.account)
        current = current.copy(pending = listOf(next.copy(resolution = proof, receipt = proof.receipt)) + current.pending.drop(1)); journal.save(current)
        if (proof.outcome == "cancelled") {
            current = current.copy(pending = current.pending.drop(1).map { it.copy(needsResolution = true) }, resolutions = current.resolutions.orEmpty() + proof)
            journal.save(current)
            return@withLock current
        }
        current = current.copy(pending = listOf(current.pending.first().copy(rejected = false, needsResolution = false)) + current.pending.drop(1))
        journal.save(current)
        current
    }
    suspend fun resolveStart(): CountWorkspace? = mutex.withLock {
        var start = journal.start() ?: error(text(R.string.no_open_start)); owner(start.owner)
        start = start.copy(needsResolution = true); journal.saveStart(start)
        val request = CountResolveRequest(null, GsonBuilder().serializeNulls().create().toJsonTree(start.command).asJsonObject)
        val proof = start.resolution ?: api.resolveOperation(start.command.operation_id, request, start.owner.account, RfidServer(start.owner.server)).data()
        owner(start.owner); proof.validate(request, start.owner.account)
        journal.saveResolution(proof)
        start = start.copy(resolution = proof, receipt = proof.receipt, rejected = false, needsResolution = false); journal.saveStart(start)
        if (proof.outcome == "cancelled") { journal.clearStart(); return@withLock null }
        executeStart()
    }
    suspend fun updateCapture(countId: String, update: (CountWorkspace) -> CountWorkspace): CountWorkspace = mutex.withLock {
        val current = journal.read() ?: error(text(R.string.open_count)); owner(current.owner)
        require(current.detail.check.id == countId && current.detail.check.status == "in_progress") { text(R.string.count_has_changed) }
        update(current).also { require(it.owner == current.owner && it.detail == current.detail && it.pending == current.pending); if (it != current) journal.save(it) }
    }
    suspend fun sync(): CountWorkspace = mutex.withLock {
        var current = journal.read() ?: error(text(R.string.open_count)); owner(current.owner)
        while (current.pending.isNotEmpty()) {
            var next = current.pending.first()
            check(!next.rejected && !next.needsResolution && next.resolution?.outcome != "cancelled") { text(R.string.ask_server_about_request_dependent_requests) }
            if (next.receipt == null) {
                val first = !next.attempted
                next = next.copy(attempted = true)
                current = current.copy(pending = listOf(next) + current.pending.drop(1)); journal.save(current)
                val response = api.command(current.detail.check.id, next.command, current.owner.account, RfidServer(current.owner.server))
                if (first && response.code() in listOf(400, 403, 404, 409, 422)) {
                    current = current.copy(pending = listOf(next.copy(rejected = true)) + current.pending.drop(1)); journal.save(current)
                }
                val receipt = response.data()
                receipt.validate(next.command, current.detail, current.owner.account)
                next = next.copy(receipt = receipt)
                current = current.copy(pending = listOf(next) + current.pending.drop(1))
                journal.save(current) // Durable accepted proof before applying or any refresh.
            }
            owner(current.owner)
            val receipt = next.receipt!!
            receipt.validate(next.command, current.detail, current.owner.account)
            if (next.command.action != "measure") {
                val detail = api.detail(current.detail.check.id, current.owner.account, RfidServer(current.owner.server)).data()
                owner(current.owner)
                require(detail.check.id == current.detail.check.id && detail.check.tenant_id == current.owner.account.tenantId && detail.check.revision >= receipt.check.revision)
                val affected = next.command.equipment_id
                val capture = if (next.command.action == "recount_equipment") current.captureState.copy(
                    drafts = current.captureState.drafts.filterKeys { !it.startsWith("$affected:") },
                    observations = current.captureState.observations.map { if (it.equipmentId == affected) it.copy(status = "excluded", exclusionReason = text(R.string.recount_earlier_scan), message = text(R.string.previous_count_round)) else it }) else current.capture
                current = current.copy(detail = detail, pending = current.pending.drop(1), proofs = current.proofs + receipt, capture = capture)
                journal.save(current)
                continue
            }
            val changes = receipt.lines.associateBy { it.key }
            current = current.copy(detail = current.detail.copy(check = receipt.check,
                lines = current.detail.lines.map { changes[it.key] ?: it }), pending = current.pending.drop(1), proofs = current.proofs + receipt)
            journal.save(current)
        }
        val latest = api.detail(current.detail.check.id, current.owner.account, RfidServer(current.owner.server)).data()
        owner(current.owner)
        require(latest.check.id == current.detail.check.id && latest.check.tenant_id == current.owner.account.tenantId && latest.check.revision >= current.detail.check.revision)
        current.copy(detail = latest).also(journal::save)
    }
    suspend fun resolve(identifier: String, isRfid: Boolean): String {
        val current = restore() ?: error(text(R.string.open_count))
        val value = if (isRfid) canonicalEpc(identifier) else identifier.trim().also { require(it.isNotEmpty()) }
        if (!isRfid) {
            val local = current.detail.equipment.filter { it.barcode.isNotBlank() && it.barcode == value }
            require(local.size <= 1) { text(R.string.barcode_belongs_several_items_choose_item) }
            if (local.size == 1) return local.single().equipment_id
        }
        owner(current.owner)
        val response = rfid.resolveDevice(value, if (isRfid) "rfid" else "barcode", current.owner, current.detail.equipment.map { it.equipment_id }.toSet())
        if (response.code() == 404) throw IdentifierNotFound()
        val equipment = response.data(); owner(current.owner); requireUuid(equipment.id)
        require(equipment.loan == null) { text(R.string.loaned_device_not_counted) }
        if (isRfid) require(equipment.rfid_tag?.let(::canonicalEpc) == value) { text(R.string.rfid_response_does_not_match_tag) }
        return equipment.id
    }
}
