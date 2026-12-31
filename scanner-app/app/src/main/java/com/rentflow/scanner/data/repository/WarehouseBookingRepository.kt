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

/** Suggested reason, so that new goods need no typing. */
/** Suggested reason, saved with the booking in the language of the person who books. */
val RECEIVE_REASON: String get() = text(R.string.receive_reason)
data class WarehouseDraft(val id: String, val owner: RfidOwner, val equipment: EquipmentDto, val selection: LocationSelection,
    val action: String = "receive_stock", val location: String? = null, val quantity: String = "", val condition: String = "good",
    val reason: String = "", val reference: String = "", val command: WarehouseCommand? = null,
    val receipt: WarehouseReceipt? = null, val resolving: Boolean = false, val resolution: WarehouseResolution? = null,
    val error: String? = null, val locationChosen: Boolean = false)
data class WarehouseArticles(val items: List<EquipmentDto>, val page: Int, val total: Long)
data class WarehouseHistory(val items: List<WarehouseReceipt>, val page: Int, val total: Long)
data class WarehouseIdentity(val equipment: EquipmentDto, val cached: Boolean = false)

@Singleton
class WarehouseBookingJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("warehouse_bookings", Context.MODE_PRIVATE)
    private val gson = GsonBuilder().serializeNulls().create()
    val changes = MutableStateFlow(0L)
    @Synchronized fun all(owner: RfidOwner): List<WarehouseDraft> = prefs.all.values.map { gson.fromJson(it as String, WarehouseDraft::class.java) }.filter { it.owner == owner }
    @Synchronized fun save(value: WarehouseDraft) {
        check(prefs.edit().putString(value.id, gson.toJson(value)).commit()) { text(R.string.stock_request_could_not_saved_on) }
        changes.value++
    }
}

@Singleton
class WarehouseBookingRepository @Inject constructor(private val api: WarehouseBookingApi, private val rfid: RfidApi,
    private val stock: LocationStockRepository, private val journal: WarehouseBookingJournal) {
    private val mutex = Mutex()
    val ownerChanges get() = stock.ownerChanges
    suspend fun owner() = stock.owner()
    private suspend fun checkOwner(expected: RfidOwner) { check(owner() == expected) { text(R.string.server_or_account_changed_continue_request) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.stock_request_failed_http, code()))
        return body()?.data ?: error(text(R.string.incomplete_stock_response))
    }
    suspend fun drafts(): List<WarehouseDraft> = mutex.withLock { val owner = owner(); journal.all(owner).also { checkOwner(owner) } }
    private suspend fun current(id: String): WarehouseDraft {
        val owner = owner(); val value = journal.all(owner).singleOrNull { it.id == id } ?: error(text(R.string.open_saved_request_in_its_own))
        checkOwner(owner); return value
    }
    suspend fun search(query: String, page: Int, expected: RfidOwner): WarehouseArticles {
        checkOwner(expected); require(page > 0)
        val response = rfid.countEquipment(query.trim().takeIf { it.isNotEmpty() }, page, owner = expected.account, server = RfidServer(expected.server))
        if (!response.isSuccessful) throw authFailure(response.code(), response.errorBody()?.string(), text(R.string.item_search_failed_2))
        val body = response.body() ?: error(text(R.string.item_data_missing)); val meta = body.meta
        val rows = body.data ?: if (page == 1 && (meta.total == null || meta.total == 0L)) emptyList() else error(text(R.string.item_data_missing))
        require(meta.page == page && meta.per_page == 50)
        val total = meta.total ?: if (page == 1 && rows.isEmpty()) 0L else error(text(R.string.total_number_missing))
        val offset = (page.toLong() - 1) * 50
        require(offset <= total && rows.size.toLong() == minOf(50L, total - offset)) { text(R.string.item_list_has_changed_search_again_2) }
        require(rows.map { it.id }.distinct().size == rows.size)
        rows.forEach { requireUuid(it.id); require(it.tenant_id == expected.account.tenantId) }
        checkOwner(expected); return WarehouseArticles(rows.map { EquipmentDto(it.id, it.barcode, it.name) }, page, total)
    }
    suspend fun identify(raw: String, isRfid: Boolean, expected: RfidOwner): WarehouseIdentity {
        checkOwner(expected)
        val value = if (isRfid) canonicalEpc(raw) else raw.trim()
        require(value.isNotBlank() && value.toByteArray(Charsets.UTF_8).size <= 255)
        val cached = journal.all(expected).map { it.equipment }.distinctBy { it.id }.filter {
            it.hasCode(value, isRfid)
        }
        fun cachedOrThrow(error: Exception): WarehouseIdentity {
            if (cached.size == 1) return WarehouseIdentity(cached.single(), true)
            throw error
        }
        try {
            val response = rfid.resolveDevice(value, if (isRfid) "rfid" else "barcode", expected)
            checkOwner(expected)
            if (response.code() >= 500) return cachedOrThrow(java.io.IOException(text(R.string.lookup_server_not_reachable)))
            if (response.code() == 404) throw IdentifierNotFound()
            val item = response.data(); requireUuid(item.id)
            require(item.hasCode(value, isRfid))
            return WarehouseIdentity(item)
        } catch (e: java.io.IOException) { checkOwner(expected); return cachedOrThrow(e) }
    }
    suspend fun select(equipment: EquipmentDto, expected: RfidOwner): WarehouseDraft = mutex.withLock {
        checkOwner(expected); requireUuid(equipment.id)
        journal.all(expected).lastOrNull { it.equipment.id == equipment.id && it.receipt == null && it.resolution?.outcome != "cancelled" }?.let { return@withLock it }
        val selection = stock.select(equipment.id); checkOwner(expected); require(selection.owner == expected)
        WarehouseDraft(UUID.randomUUID().toString(), expected, equipment, selection, reason = RECEIVE_REASON).also(journal::save)
    }
    suspend fun edit(id: String, action: String? = null, location: String? = null, changeLocation: Boolean = false,
        quantity: String? = null, condition: String? = null, reason: String? = null, reference: String? = null): WarehouseDraft = mutex.withLock {
        val draft = current(id); check(draft.command == null) { text(R.string.request_already_sent) }
        val selectedAction = action ?: draft.action
        require(selectedAction in listOf("receive_stock", "block_stock"))
        val selectedCondition = condition ?: if (selectedAction == "block_stock" && draft.condition !in listOf("damaged", "decommissioned")) "damaged" else draft.condition
        require(selectedCondition in warehouseConditions); require(quantity == null || quantity.length <= 10)
        require(reason == null || reason.toByteArray(Charsets.UTF_8).size <= 2000); require(reference == null || reference.toByteArray(Charsets.UTF_8).size <= 200)
        val selectedLocation = if (changeLocation) location else draft.location
        require(selectedLocation == null || draft.selection.locations.any { it.id == selectedLocation }) { text(R.string.location_not_in_saved_list) }
        draft.copy(action = selectedAction, location = selectedLocation, locationChosen = draft.locationChosen || changeLocation, quantity = quantity ?: draft.quantity,
            condition = selectedCondition, reason = reason ?: draft.reason, reference = reference ?: draft.reference, error = null).also(journal::save)
    }
    suspend fun freeze(id: String): WarehouseDraft = mutex.withLock {
        val draft = current(id); if (draft.command != null) return@withLock draft
        require(draft.locationChosen) { text(R.string.choose_location_not_assigned_possible_too) }
        val command = WarehouseCommand(UUID.randomUUID().toString(), draft.action, draft.selection.stock.stock_revision, draft.location,
            draft.quantity.trim().toLongOrNull() ?: error(text(R.string.enter_whole_number_above_0)), draft.condition, draft.reason.trim(), draft.reference.trim())
        command.validate(); warehousePreview(draft.selection.stock, command)
        require(command.location_id == null || draft.selection.locations.any { it.id == command.location_id && (draft.action == "block_stock" || it.is_active) }) { text(R.string.choose_active_target_location_2) }
        draft.copy(command = command, error = null).also(journal::save)
    }
    suspend fun refresh(id: String): WarehouseDraft = mutex.withLock {
        val draft = current(id); check(draft.command == null) { text(R.string.clarify_sent_request_with_server_first) }
        val selection = stock.select(draft.equipment.id); checkOwner(draft.owner); require(selection.owner == draft.owner)
        draft.copy(selection = selection, error = text(R.string.stock_updated_check_quantity_location_again)).also(journal::save)
    }
    suspend fun submit(id: String): WarehouseDraft = mutex.withLock {
        val draft = current(id); if (draft.receipt != null) return@withLock draft
        val command = draft.command ?: error(text(R.string.confirm_request_first))
        check(!draft.resolving && draft.resolution?.outcome != "cancelled") { text(R.string.continue_clarification_do_not_send_cancelled_request) }
        try {
            val receipt = api.command(draft.equipment.id, command, draft.owner.account, RfidServer(draft.owner.server)).data()
            checkOwner(draft.owner); receipt.validate(draft.owner.account, draft.equipment.id, command, draft.selection.stock)
            draft.copy(receipt = receipt, error = null).also(journal::save)
        } catch (e: Exception) { journal.save(draft.copy(error = bookingError(e))); throw e }
    }
    suspend fun resolve(id: String): WarehouseDraft = mutex.withLock {
        var draft = current(id); if (draft.receipt != null || draft.resolution?.outcome == "cancelled") return@withLock draft
        val command = draft.command ?: error(text(R.string.no_sent_request))
        draft = draft.copy(resolving = true); journal.save(draft)
        try {
            val result = api.resolve(draft.equipment.id, command.operation_id, WarehouseResolve(command), draft.owner.account, RfidServer(draft.owner.server)).data()
            checkOwner(draft.owner); result.validate(command, draft.selection.stock, draft.owner.account)
            draft.copy(resolution = result, receipt = result.receipt, resolving = false, error = null).also(journal::save)
        } catch (e: Exception) { journal.save(draft.copy(error = bookingError(e))); throw e }
    }
    suspend fun fresh(id: String): WarehouseDraft {
        val old = mutex.withLock { current(id).also { check(it.receipt != null || it.resolution?.outcome == "cancelled") { text(R.string.confirm_open_request_first_or_ask) } } }
        return select(old.equipment, old.owner)
    }
    suspend fun history(equipmentId: String, page: Int, expected: RfidOwner): WarehouseHistory {
        checkOwner(expected)
        val response = api.history(equipmentId, page, owner = expected.account, server = RfidServer(expected.server))
        val rows = response.data(); val meta = response.body()?.meta ?: error(text(R.string.page_information_missing_2))
        val total = meta.total ?: if (page == 1 && rows.isEmpty()) 0L else error(text(R.string.total_number_missing))
        require(meta.page == page && meta.per_page == 50 && rows.size.toLong() == minOf(50L, total - (page.toLong() - 1) * 50))
        rows.forEach { it.validate(expected.account, equipmentId) }; require(rows.map { it.operation_id }.distinct().size == rows.size)
        checkOwner(expected); return WarehouseHistory(rows, page, total)
    }
}
fun bookingError(error: Throwable): String = if (error is java.io.IOException) text(R.string.server_not_reachable_saved_stock_request) else error.message ?: text(R.string.stock_request_could_not_confirmed)
