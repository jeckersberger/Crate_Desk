package com.rentflow.scanner.data.repository

import android.content.Context
import com.google.gson.GsonBuilder
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import retrofit2.Response
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

data class LocationSelection(val owner: RfidOwner, val stock: LocationStock, val locations: List<StockLocation>)
data class PendingLocationMove(val selection: LocationSelection, val command: LocationCommand,
    val receipt: LocationReceipt? = null, val attempted: Boolean? = null, val rejected: Boolean = false)
data class VerifiedMove(val current: LocationStock, val receipt: LocationReceipt)

@Singleton
class LocationMoveJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("location_moves", Context.MODE_PRIVATE)
    private val gson = GsonBuilder().serializeNulls().create()
    fun read(): PendingLocationMove? = prefs.getString("pending", null)?.let { gson.fromJson(it, PendingLocationMove::class.java) }
    fun save(value: PendingLocationMove) {
        check(prefs.edit().putString("pending", gson.toJson(value)).commit()) { text(R.string.move_could_not_saved_safely) }
    }
    fun clear() { check(prefs.edit().remove("pending").commit()) }
}

@Singleton
class LocationStockRepository @Inject constructor(private val api: LocationStockApi,
    private val tokens: TokenManager, private val settings: SettingsDataStore, private val journal: LocationMoveJournal,
    private val offline: OfflineStore = NoOfflineStore) {
    private val mutex = Mutex()
    val ownerChanges get() = kotlinx.coroutines.flow.combine(settings.serverUrl, tokens.ownerFlow) { server, account -> server.trimEnd('/') to account }
    fun pending(): PendingLocationMove? = journal.read()
    suspend fun owner(): RfidOwner = RfidOwner(settings.serverUrl.first().trimEnd('/'), tokens.currentOwner() ?: error(text(R.string.sign_in)))
    private suspend fun checkOwner(expected: RfidOwner) { check(owner() == expected) { text(R.string.server_or_account_changed_use_original) } }
    private fun <T> Response<ApiResponse<T>>.data(): T {
        if (!isSuccessful) throw authFailure(code(), errorBody()?.string(), text(R.string.stock_request_failed, code()))
        return body()?.data ?: error(text(R.string.incomplete_stock_response_load_again))
    }
    suspend fun catalog(): List<StockLocation> = catalog(owner())
    private suspend fun catalog(owner: RfidOwner): List<StockLocation> {
        val result = mutableListOf<StockLocation>()
        var page = 1
        var total: Long? = null
        while (true) {
            checkOwner(owner)
            val response = api.locations(page, owner = owner.account, server = RfidServer(owner.server))
            val items = response.data()
            val meta = response.body()?.meta ?: error(text(R.string.page_information_locations_missing))
            require(meta.page == page && meta.per_page > 0)
            // Warehouse's Go response omits total=0. Only its exact empty first-page
            // shape proves an empty catalog; never infer zero for a nonempty page.
            val reportedTotal = meta.total ?: if (page == 1 && items.isEmpty() && meta.per_page == 100) 0L
                else error(text(R.string.total_number_locations_missing))
            if (total != null) check(total == reportedTotal) { text(R.string.list_locations_has_changed_load_again) }
            total = reportedTotal
            items.forEach { requireUuid(it.id); require(it.tenant_id == owner.account.tenantId && it.code.isNotBlank()) }
            result.addAll(items)
            require(result.map { it.id }.distinct().size == result.size && result.size.toLong() <= total)
            if (result.size.toLong() == total) break
            check(items.isNotEmpty() && items.size == meta.per_page) { text(R.string.incomplete_list_locations) }
            page++
            check(page < 10000) { text(R.string.list_locations_too_long) }
        }
        checkOwner(owner)
        return result
    }
    private suspend fun snapshot(owner: RfidOwner, id: String): LocationStock {
        checkOwner(owner)
        val stock = api.stock(id, owner.account, RfidServer(owner.server)).data()
        checkOwner(owner)
        require(stock.equipment_id == id)
        return stock
    }
    suspend fun select(id: String): LocationSelection {
        val owner = owner()
        val catalog = catalog(owner)
        val stock = snapshot(owner, id)
        require(stock.locations.all { balance -> catalog.any { it.id == balance.location_id } }) { text(R.string.stock_contains_unknown_locations_reload_locations) }
        return LocationSelection(owner, stock, catalog)
    }
    /** The locations, or without a connection those that were loaded last. Only for display and for queued bookings. */
    suspend fun catalogOrKept(): List<StockLocation> = offline.answer(CATALOG, typeOf<List<StockLocation>>()) { catalog() }

    /** Stock to issue from. Without a connection the kept stock counts, less what this device has issued since. */
    suspend fun selectForIssue(id: String): LocationSelection {
        val owner = owner()
        val catalog = catalogOrKept()
        val stock = offline.answer(STOCK + id, LocationStock::class.java) { snapshot(owner, id) }
        checkOwner(owner)
        require(stock.locations.all { balance -> catalog.any { it.id == balance.location_id } }) { text(R.string.stock_contains_unknown_locations_reload_locations) }
        return LocationSelection(owner, stock.withBookings(offline.unsent(null, id, offline.savedAt(STOCK + id))), catalog)
    }

    /** Loads and keeps the stock of several articles; an article that fails is simply missing. */
    suspend fun stocks(ids: Collection<String>): Map<String, LocationStock> = coroutineScope {
        val owner = owner()
        val permits = Semaphore(STOCK_CONCURRENCY)
        ids.distinct().map { id -> async { permits.withPermit {
            try { id to offline.answer(STOCK + id, LocationStock::class.java) { snapshot(owner, id) } }
            catch (e: CancellationException) { throw e }
            catch (_: Exception) { null }
        } } }.awaitAll().filterNotNull().toMap()
    }
    suspend fun confirm(selection: LocationSelection, from: String?, to: String?, kind: String, quantity: Long, reason: String): VerifiedMove = mutex.withLock {
        check(journal.read() == null) { text(R.string.check_open_move_first) }
        checkOwner(selection.owner)
        require(from != to && kind in listOf("available", "blocked") && quantity > 0)
        require(!selection.stock.reconciliation_required) { text(R.string.stock_needs_clarified_first) }
        require(selection.stock.quantity(from, kind) >= quantity) { text(R.string.not_enough_stock_at_source) }
        require(from == null || selection.locations.any { it.id == from })
        require(to == null || selection.locations.any { it.id == to && it.is_active }) { text(R.string.choose_active_target_location) }
        val clean = reason.trim()
        require(clean.isNotEmpty() && clean.toByteArray(Charsets.UTF_8).size <= 2000) { text(R.string.enter_reason_no_more_than_2000) }
        check(snapshot(selection.owner, selection.stock.equipment_id).samePhysical(selection.stock)) { text(R.string.stock_has_changed_load_again) }
        val command = LocationCommand(UUID.randomUUID().toString(), expected_revision = selection.stock.stock_revision,
            from_location_id = from, to_location_id = to, stock_class = kind, quantity = quantity, reason = clean)
        val pending = PendingLocationMove(selection, command, attempted = false)
        journal.save(pending)
        execute(pending)
    }
    suspend fun retry(): VerifiedMove = mutex.withLock { execute(journal.read() ?: error(text(R.string.no_open_move))) }
    suspend fun dismissRejected() = mutex.withLock {
        val pending = journal.read() ?: return@withLock
        checkOwner(pending.selection.owner)
        check(pending.rejected) { text(R.string.result_move_unclear_check_same_move) }
        journal.clear()
    }
    private suspend fun execute(original: PendingLocationMove): VerifiedMove {
        checkOwner(original.selection.owner)
        check(!original.rejected) { text(R.string.move_rejected_close_rejection_reload_stock) }
        var pending = original
        val owner = pending.selection.owner
        if (pending.receipt == null) {
            val first = pending.attempted == false
            pending = pending.copy(attempted = true)
            journal.save(pending)
            val response = api.move(pending.selection.stock.equipment_id, pending.command, owner.account, RfidServer(owner.server))
            if (first && response.code() in listOf(400, 403, 404, 409, 422)) journal.save(pending.copy(rejected = true))
            val receipt = response.data()
            receipt.validate(pending.command, pending.selection.stock, owner.account)
            pending = pending.copy(receipt = receipt)
            journal.save(pending) // Accepted proof survives a failed refresh and process death.
        }
        checkOwner(owner)
        val current = snapshot(owner, pending.selection.stock.equipment_id)
        check(current.stock_revision >= pending.receipt!!.after.stock_revision) { text(R.string.stock_shown_older_than_confirmed_move) }
        journal.clear()
        return VerifiedMove(current, pending.receipt!!)
    }

    private companion object {
        const val CATALOG = "locations"
        const val STOCK = "stock:"
        const val STOCK_CONCURRENCY = 6
    }
}
