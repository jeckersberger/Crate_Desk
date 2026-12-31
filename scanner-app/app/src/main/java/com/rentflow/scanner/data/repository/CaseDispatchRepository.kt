package com.rentflow.scanner.data.repository

import com.google.gson.JsonObject
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import retrofit2.Response
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class CaseDispatchRepository @Inject constructor(private val api: CaseDispatchApi, private val cases: FlightcaseApi,
    private val identity: RfidApi, private val stock: LocationStockRepository, private val journal: CaseDispatchJournal,
    private val protocols: BookingProtocolApi) {
    private val mutex = Mutex()
    val ownerChanges get() = stock.ownerChanges
    val changes get() = journal.changes
    suspend fun owner() = stock.owner()
    private suspend fun scope(o: RfidOwner) { check(owner() == o) { text(R.string.flightcase_request_belongs_another_account_or) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.flightcase_request_failed_http, code()))
        return body()?.data ?: error(text(R.string.incomplete_flightcase_response))
    }
    private fun <T> Response<ApiResponse<List<T>>>.page(page: Int): FlightcasePage<T> {
        val rows = data(); val m = requireNotNull(body()?.meta)
        require(m.page == page && m.per_page == 50)
        val total = m.total ?: if (page == 1 && rows.isEmpty()) 0L else error(text(R.string.total_number_missing))
        val offset = (page - 1L) * 50
        require(offset <= total && rows.size.toLong() == minOf(50L, total - offset))
        return FlightcasePage(rows, page, total)
    }
    suspend fun local(): List<CaseWorkspace> { val o = owner(); return journal.all(o).also { scope(o) } }
    suspend fun read(id: String): CaseWorkspace { val o = owner(); return journal.all(o).single { it.id == id }.also { scope(o); it.snapshot.validate(o.account.tenantId); it.policy.validate(it.snapshot, o.account.tenantId); it.dispatch?.validate(o.account.tenantId) } }
    suspend fun listCases(query: String, page: Int): FlightcasePage<FlightcaseHeader> {
        val o = owner(); val result = cases.list(page, search = query, owner = o.account, server = RfidServer(o.server)).page(page)
        scope(o); result.items.forEach { it.validate(o.account.tenantId) }; return result
    }
    suspend fun listDispatches(page: Int): FlightcasePage<CaseDispatch> {
        val o = owner(); val result = api.list(page, owner = o.account, server = RfidServer(o.server)).page(page)
        scope(o); result.items.forEach { it.validate(o.account.tenantId) }; return result
    }
    suspend fun findByBarcode(barcode: String): FlightcasePage<CaseDispatch> {
        val o = owner(); val snapshot = cases.resolve(barcode.trim(), o.account, RfidServer(o.server)).data()
        snapshot.validate(o.account.tenantId); require(snapshot.`case`.barcode == barcode.trim())
        val result = api.list(1, caseId = snapshot.`case`.id, owner = o.account, server = RfidServer(o.server)).page(1)
        scope(o); result.items.forEach { it.validate(o.account.tenantId); require(it.case_id == snapshot.`case`.id) }; return result
    }
    suspend fun reload(id: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); val old = requireNotNull(w.dispatch)
        val d = api.detail(old.id, w.owner.account, RfidServer(w.owner.server)).data(); scope(w.owner); d.validate(w.owner.account.tenantId)
        require(d.id == old.id && d.case_id == old.case_id && d.project_id == old.project_id && d.revision >= old.revision)
        w.copy(dispatch = d, snapshot = d.snapshot, policy = d.policy, selections = emptyMap(), acknowledgedWarnings = emptySet(),
            error = text(R.string.current_state_loaded_check_saved_quantities)).also(journal::save)
    }
    suspend fun projects(query: String, page: Int): FlightcasePage<Project> {
        val o = owner(); val result = api.projects(query, page, owner = o.account, server = RfidServer(o.server)).page(page)
        scope(o); result.items.forEach { requireUuid(it.id) }; return result
    }
    suspend fun open(caseId: String? = null, barcode: String? = null): CaseWorkspace = mutex.withLock {
        val o = owner(); require((caseId == null) != (barcode == null))
        val snapshot = if (caseId != null) cases.snapshot(caseId, o.account, RfidServer(o.server)).data()
            else cases.resolve(barcode!!.trim(), o.account, RfidServer(o.server)).data()
        snapshot.validate(o.account.tenantId); require(snapshot.`case`.is_active)
        require(if (caseId != null) snapshot.`case`.id == caseId else snapshot.`case`.barcode == barcode!!.trim())
        val policy = api.policy(snapshot.`case`.id, o.account, RfidServer(o.server)).data(); policy.validate(snapshot, o.account.tenantId); scope(o)
        CaseWorkspace(UUID.randomUUID().toString(), o, snapshot, policy).also(journal::save)
    }
    suspend fun resume(dispatchId: String): CaseWorkspace = mutex.withLock {
        val o = owner(); journal.all(o).singleOrNull { it.dispatch?.id == dispatchId }?.let { return@withLock it }
        val d = api.detail(dispatchId, o.account, RfidServer(o.server)).data(); scope(o); d.validate(o.account.tenantId); require(d.id == dispatchId)
        CaseWorkspace(UUID.randomUUID().toString(), o, d.snapshot, d.policy, dispatch = d, notes = d.notes, measured = d.check?.measurements?.associate { it.equipment_id to (it.quantity?.toString() ?: "") }.orEmpty(),
            observations = d.check?.observations?.map { FlightcaseSeen(it, if (it.equipment_id == null) "unknown" else "known") }.orEmpty(),
            lines = d.lines.associate { it.equipment_id to CaseLineInput(it.quantity.toString(), it.allocation_id, it.from_location_id, true) }).also(journal::save)
    }
    private suspend fun editable(id: String): CaseWorkspace = read(id).also {
        check(it.pending == null || it.pending.receipt != null || it.pending.resolution?.outcome == "cancelled") { text(R.string.retry_or_clarify_open_request_first) }
    }
    suspend fun inputs(value: CaseWorkspace): CaseWorkspace = mutex.withLock {
        val current = editable(value.id); require(current.owner == value.owner && current.dispatch == value.dispatch)
        current.copy(lines = value.lines, notes = value.notes, measured = value.measured, returns = value.returns,
            containerReturned = value.containerReturned, acknowledgedWarnings = value.acknowledgedWarnings).also(journal::save)
    }
    suspend fun project(id: String, project: Project): CaseWorkspace = mutex.withLock {
        val w = editable(id); require(w.dispatch == null)
        val rows = api.allocations(project.id, w.owner.account, RfidServer(w.owner.server)).data(); scope(w.owner)
        rows.forEach { require(it.project_id == project.id); requireUuid(requireNotNull(it.id)); requireUuid(requireNotNull(it.equipment_id)); require(requireNotNull(it.quantity) > 0) }
        w.copy(project = project, allocations = rows, lines = emptyMap()).also(journal::save)
    }
    suspend fun allocationChoices(id: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); val d = requireNotNull(w.dispatch); require(d.status == "draft")
        val rows = api.allocations(d.project_id, w.owner.account, RfidServer(w.owner.server)).data(); scope(w.owner)
        rows.forEach { require(it.project_id == d.project_id); requireUuid(requireNotNull(it.id)); requireUuid(requireNotNull(it.equipment_id)) }
        w.copy(allocations = rows).also(journal::save)
    }
    suspend fun loadStocks(id: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); val loaded = caseStockNeeds(w).associateWith { stock.select(it) }
        scope(w.owner); require(loaded.values.all { it.owner == w.owner })
        caseDefaults(w.copy(selections = w.selections + loaded)).also(journal::save)
    }
    suspend fun freeze(id: String, action: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); val operation = UUID.randomUUID().toString()
        val pending = buildCaseAction(w, operation, action)
        w.copy(pending = pending, pastActions = w.pastActions + listOfNotNull(w.pending), error = null).also(journal::save)
    }
    suspend fun submit(id: String): CaseWorkspace = mutex.withLock {
        val w = read(id); val p = requireNotNull(w.pending)
        if (p.receipt != null) return@withLock w
        check(!p.resolving && p.resolution == null) { text(R.string.continue_clarification) }
        try {
            val movement = p.action in listOf("checkout", "return")
            val ack = if (movement) api.movement(requireNotNull(p.target), requireNotNull(p.command), w.owner.account, RfidServer(w.owner.server)).data() else null
            val receipt = ack?.receipt ?: if (p.create != null) api.create(p.create, w.owner.account, RfidServer(w.owner.server)).data()
                else api.command(requireNotNull(p.target), requireNotNull(p.command), w.owner.account, RfidServer(w.owner.server)).data()
            scope(w.owner); receipt.validate(w.owner.account, p); ack?.validate(p, w.owner.account)
            accepted(w, p, receipt, ack?.events.orEmpty())
        } catch (e: Exception) { journal.save(w.copy(error = e.message)); throw e }
    }
    private fun accepted(w: CaseWorkspace, p: PendingCaseAction, receipt: CaseDispatchReceipt, events: List<JsonObject>): CaseWorkspace {
        val d = requireNotNull(receipt.dispatch)
        val group = if (p.action in listOf("checkout", "return") && events.isNotEmpty()) listOf(CaseGroupProof(receipt, events, caseUuid(w.owner.account.tenantId, "case-session:${p.operation}"))) else emptyList()
        return w.copy(dispatch = d, snapshot = d.snapshot, policy = d.policy, pending = p.copy(receipt = receipt),
            receipts = w.receipts + receipt, groups = w.groups + group, error = null,
            returns = if (p.action == "return") emptyMap() else w.returns,
            measured = if (p.action == "prepare") emptyMap() else w.measured,
            observations = if (p.action == "prepare") emptyList() else w.observations).also(journal::save)
    }
    suspend fun resolve(id: String): CaseWorkspace = mutex.withLock {
        var w = read(id); var p = requireNotNull(w.pending); if (p.receipt != null || p.resolution?.outcome == "cancelled") return@withLock w
        p = p.copy(resolving = true); w = w.copy(pending = p); journal.save(w)
        val request = CaseResolve(p.target, p.action, caseGson.toJsonTree(p.create ?: p.command).asJsonObject)
        val ack = if (p.action in listOf("checkout", "return")) api.movementResolve(p.operation, request, w.owner.account, RfidServer(w.owner.server)).data() else null
        val resolution = ack?.resolution ?: api.resolve(p.operation, request, w.owner.account, RfidServer(w.owner.server)).data()
        scope(w.owner); resolution.validate(p, w.owner.account)
        if (resolution.receipt != null) {
            if (ack != null) CaseMovementAck(resolution.receipt, ack.events).validate(p, w.owner.account)
            accepted(w, p.copy(resolving = false, resolution = resolution), resolution.receipt, ack?.events.orEmpty())
        } else { require(ack == null || ack.events.isEmpty()); w.copy(pending = p.copy(resolving = false, resolution = resolution), error = null).also(journal::save) }
    }
    suspend fun history(id: String, page: Int): FlightcasePage<CaseDispatchReceipt> {
        val w = read(id); val d = requireNotNull(w.dispatch)
        val result = api.history(d.id, page, owner = w.owner.account, server = RfidServer(w.owner.server)).page(page)
        scope(w.owner); result.items.forEach { it.validate(w.owner.account); require(it.dispatch?.id == d.id) }; return result
    }
    suspend fun prepareProtocol(id: String, operation: String, signature: String?): CaseWorkspace = mutex.withLock {
        val w = read(id); val group = w.groups.single { it.receipt.operation_id == operation }
        require(group.protocol == null) { text(R.string.confirmed_record_cannot_changed) }
        signature?.let(::signatureDigest)
        val d = requireNotNull(group.receipt.dispatch)
        val request = FinalizeBookingRequest(if (group.receipt.action == "checkout") "checkout" else "checkin", d.project_id,
            group.events.map { it.caseText("id") }, signature)
        require(group.finalizeRequest == null || group.finalizeRequest == request) { text(R.string.retry_saved_record_unchanged) }
        w.copy(groups = w.groups.map { if (it.receipt.operation_id == operation) it.copy(finalizeRequest = request) else it }).also(journal::save)
    }
    suspend fun protocol(id: String, operation: String): CaseWorkspace = mutex.withLock {
        val w = read(id); val group = w.groups.single { it.receipt.operation_id == operation }
        if (group.protocol != null) return@withLock w
        val request = requireNotNull(group.finalizeRequest) { text(R.string.choose_signature_or_finish_without_signature) }
        val receipt = protocols.finalize(group.sessionId, request, w.owner.account, RfidServer(w.owner.server)).data()
        scope(w.owner); verifyCaseProtocol(receipt, group, w.owner)
        w.copy(groups = w.groups.map { if (it.receipt.operation_id == operation) it.copy(protocol = receipt) else it }).also(journal::save)
    }
    suspend fun observe(id: String, raw: String, rfid: Boolean): CaseWorkspace = mutex.withLock {
        val w = editable(id); require(w.dispatch?.status == "prepared")
        val value = if (rfid) canonicalEpc(raw) else raw.trim(); require(value.isNotBlank() && value.toByteArray().size <= 255)
        val kind = if (rfid) "rfid" else "barcode"
        if (w.observations.any { it.observation.kind == kind && it.observation.value == value }) return@withLock w
        require(w.observations.size < 1000)
        val matches = w.snapshot.items.filter { if (rfid) it.rfid.rfid_tag == value else it.barcode.isNotBlank() && it.barcode == value }
        val match = matches.singleOrNull()
        val seen = FlightcaseSeen(FlightcaseObservation(kind, value, match?.equipment_id, if (rfid) match?.rfid?.rfid_revision else null),
            if (match != null) "known" else if (matches.size > 1) "ambiguous" else "pending")
        w.copy(observations = w.observations + seen).also(journal::save)
    }
    suspend fun removeObservation(id: String, key: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); require(w.dispatch?.status == "prepared")
        require(w.observations.any { it.observation.key == key }) { text(R.string.code_no_longer_recorded) }
        w.copy(observations = w.observations.filterNot { it.observation.key == key }).also(journal::save)
    }
    suspend fun identify(id: String, key: String): CaseWorkspace = mutex.withLock {
        val w = editable(id); val row = w.observations.single { it.observation.key == key }; val ob = row.observation
        val response = identity.resolveDevice(ob.value, ob.kind, w.owner, w.snapshot.items.map { it.equipment_id }.toSet()); scope(w.owner)
        val seen = if (response.code() == 404) FlightcaseSeen(ob.copy(equipment_id = null, rfid_revision = null), "unknown", text(R.string.not_assigned)) else {
            val e = response.data(); requireUuid(e.id)
            val revision = if (ob.kind == "rfid") identity.snapshot(e.id, w.owner.account, RfidServer(w.owner.server)).data().also { require(it.equipment_id == e.id && e.hasCode(ob.value, true) && (e.loan != null || it.rfid_tag == ob.value)) }.rfid_revision
                else { require(e.hasCode(ob.value, false)); null }
            FlightcaseSeen(ob.copy(equipment_id = e.id, rfid_revision = revision), "known", e.title)
        }
        scope(w.owner); w.copy(observations = w.observations.map { if (it.observation.key == key) seen else it }).also(journal::save)
    }
}
