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

data class TransferWorkspace(val owner: RfidOwner, val catalog: List<StockLocation>, val detail: TransferDetail? = null,
    val create: TransferCreate? = null, val command: TransferCommand? = null, val receipt: TransferReceipt? = null,
    val attempted: Boolean = false, val rejected: Boolean = false, val proofs: List<TransferReceipt> = emptyList()) {
    val pending get() = create != null || command != null
}
@Singleton
class TransferJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("stock_transfers", Context.MODE_PRIVATE)
    private val gson = GsonBuilder().serializeNulls().create()
    fun read(): TransferWorkspace? = prefs.getString("workspace", null)?.let { gson.fromJson(it, TransferWorkspace::class.java) }
    fun save(value: TransferWorkspace) { check(prefs.edit().putString("workspace", gson.toJson(value)).commit()) { text(R.string.transfer_could_not_saved_on_device) } }
    fun clear() { check(prefs.edit().remove("workspace").commit()) }
}
@Singleton
class StockTransferRepository @Inject constructor(private val api: StockTransferApi, private val locations: LocationStockRepository,
    private val rfid: RfidApi, private val journal: TransferJournal) {
    private val mutex = Mutex()
    private suspend fun owner(scope: RfidOwner) { check(locations.owner() == scope) { text(R.string.sign_in_with_original_server_user) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.transfer_failed, code()))
        return body()?.data ?: error(text(R.string.incomplete_transfer_response))
    }
    suspend fun restore(): TransferWorkspace? = journal.read()?.also { owner(it.owner) }
    suspend fun catalog() = locations.catalog()
    suspend fun resolve(raw: String, isRfid: Boolean): EquipmentDto {
        val scope = locations.owner(); val identifier = if (isRfid) canonicalEpc(raw) else raw.trim().also { require(it.isNotEmpty()) }
        val response = rfid.resolveDevice(identifier, if (isRfid) "rfid" else "barcode", scope)
        if (response.code() == 404) throw IdentifierNotFound()
        val equipment = response.data(); owner(scope); requireUuid(equipment.id)
        if (isRfid) require(equipment.hasCode(identifier, true))
        return equipment
    }
    suspend fun selection(id: String) = locations.select(id)
    suspend fun list(): List<TransferHeader> {
        val scope = locations.owner(); val all = mutableListOf<TransferHeader>(); var page = 1
        while (true) {
            owner(scope)
            val response = api.list(page, owner = scope.account, server = RfidServer(scope.server)); val rows = response.data()
            val meta = response.body()?.meta ?: error(text(R.string.page_information_missing_2))
            require(meta.page == page && meta.per_page > 0)
            rows.forEach { requireUuid(it.id); require(it.tenant_id == scope.account.tenantId && it.revision > 0) }
            all += rows; require(all.map { it.id }.distinct().size == all.size)
            val total = meta.total ?: if (page == 1 && rows.isEmpty()) 0 else error(text(R.string.total_number_missing))
            require(all.size <= total); if (all.size.toLong() == total) break
            require(rows.isNotEmpty()); page++; require(page < 10000)
        }
        owner(scope); return all
    }
    private suspend fun detail(id: String, scope: RfidOwner): TransferDetail {
        owner(scope); val result = api.detail(id, scope.account, RfidServer(scope.server)).data(); owner(scope)
        require(result.transfer.id == id && result.transfer.tenant_id == scope.account.tenantId)
        return result
    }
    suspend fun open(id: String): TransferWorkspace = mutex.withLock {
        val scope = locations.owner(); val existing = journal.read()
        existing?.let { owner(it.owner); check(!it.pending) { text(R.string.check_open_transfer_request_first) } }
        val catalog = locations.catalog(); val current = detail(id, scope)
        TransferWorkspace(scope, catalog, current).also(journal::save)
    }
    suspend fun create(items: List<TransferPlan>): TransferWorkspace = mutex.withLock {
        require(items.size in 1..200)
        journal.read()?.let { owner(it.owner); check(!it.pending) { text(R.string.check_open_request_first) } }
        val scope = locations.owner(); val catalog = locations.catalog(); owner(scope)
        items.forEach {
            requireUuid(it.equipment_id)
            require(it.quantity in 1..Int.MAX_VALUE.toLong() && it.stock_class in listOf("available", "blocked") && it.from_location_id != it.to_location_id)
            require(catalog.any { l -> l.id == it.from_location_id } && catalog.any { l -> l.id == it.to_location_id && l.is_active })
        }
        journal.save(TransferWorkspace(scope, catalog, create = TransferCreate(UUID.randomUUID().toString(), items)))
        execute()
    }
    suspend fun command(action: String, items: List<TransferItem>, reason: String): TransferWorkspace = mutex.withLock {
        val w = journal.read() ?: error(text(R.string.open_transfer)); owner(w.owner); check(!w.pending)
        require(reason.trim().isNotEmpty() && reason.toByteArray().size <= 2000)
        val selected = w.detail ?: error(text(R.string.open_transfer))
        val fresh = detail(selected.transfer.id, w.owner)
        require(fresh.transfer.revision == selected.transfer.revision) { text(R.string.transfer_has_changed_reload_check_again) }
        if (action in listOf("dispatch", "cancel")) require(fresh.transfer.status == "planned" && items.isEmpty())
        else {
            require(action in listOf("receive", "return_to_source", "resolve_loss") && fresh.transfer.status == "in_transit" && items.isNotEmpty())
            require(items.map { it.line_id }.distinct().size == items.size)
            items.forEach { item ->
                val line = fresh.lines.single { it.id == item.line_id }
                val quantity = if (action == "resolve_loss") item.quantity ?: error(text(R.string.quantity_missing)) else {
                    val a = item.quantity_available ?: error(text(R.string.available_quantity_missing)); val b = item.quantity_blocked ?: error(text(R.string.blocked_quantity_missing))
                    require(a in 0..Int.MAX_VALUE.toLong() && b in 0..Int.MAX_VALUE.toLong() && (line.stock_class != "blocked" || a == 0L)); a + b
                }
                require(quantity in 1..line.quantity_in_transit)
            }
        }
        val affected = if (action == "dispatch") fresh.lines.map { it.equipment_id }.toSet()
            else fresh.lines.filter { l -> items.any { it.line_id == l.id } }.map { it.equipment_id }.toSet()
        val revisions = fresh.equipment.filter { it.equipment_id in affected }.map { TransferRevision(it.equipment_id, it.stock.stock_revision) }
        val command = TransferCommand(UUID.randomUUID().toString(), action, fresh.transfer.revision, reason.trim(), revisions, items)
        journal.save(w.copy(detail = fresh, command = command, receipt = null, attempted = false, rejected = false))
        execute()
    }
    suspend fun retry(): TransferWorkspace = mutex.withLock { execute() }
    suspend fun dismissRejected(): TransferWorkspace? = mutex.withLock {
        val w = journal.read() ?: error(text(R.string.no_request)); owner(w.owner); require(w.rejected)
        if (w.detail == null) { journal.clear(); null }
        else w.copy(command = null, create = null, receipt = null, attempted = false, rejected = false).also(journal::save)
    }
    private suspend fun execute(): TransferWorkspace {
        var w = journal.read() ?: error(text(R.string.no_request)); owner(w.owner); require(w.pending && !w.rejected) { text(R.string.close_rejected_request_check_again) }
        if (w.receipt == null) {
            val first = !w.attempted; w = w.copy(attempted = true); journal.save(w)
            val response = if (w.create != null) api.create(w.create, w.owner.account, RfidServer(w.owner.server))
                else api.command(w.detail!!.transfer.id, w.command!!, w.owner.account, RfidServer(w.owner.server))
            if (first && response.code() in listOf(400, 403, 404, 409, 422)) journal.save(w.copy(rejected = true))
            val receipt = response.data()
            if (w.create != null) {
                require(receipt.operation_id == w.create.operation_id && receipt.action == "create" && receipt.actor_id == w.owner.account.userId)
                require(receipt.transfer.tenant_id == w.owner.account.tenantId && receipt.transfer.id == receipt.transfer_id && receipt.transfer.revision == 1L && receipt.transfer.status == "planned")
                require(receipt.lines.map { it.plan() }.groupingBy { it }.eachCount() == w.create.items.groupingBy { it }.eachCount() && receipt.changes.isEmpty())
                require(receipt.lines.all { it.quantity_dispatched == 0L })
            } else receipt.validate(w.command!!, w.detail!!, w.owner.account)
            w = w.copy(receipt = receipt); journal.save(w)
        }
        owner(w.owner)
        val current = detail(w.receipt!!.transfer_id, w.owner)
        require(current.transfer.revision >= w.receipt!!.transfer.revision)
        return w.copy(detail = current, create = null, command = null, receipt = null, attempted = false, proofs = w.proofs + w.receipt!!).also(journal::save)
    }
}
