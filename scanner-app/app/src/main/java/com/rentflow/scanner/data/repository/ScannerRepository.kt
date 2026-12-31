package com.rentflow.scanner.data.repository

import android.content.Context
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.CreateCustomerRequest
import com.rentflow.scanner.data.api.CreateProjectRequest
import com.rentflow.scanner.data.api.CustomerDto
import com.rentflow.scanner.data.api.ProjectCreated
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.EquipmentDto
import com.rentflow.scanner.data.api.ScanEventDto
import com.rentflow.scanner.data.api.SessionDto
import com.rentflow.scanner.data.api.authFailure
import com.rentflow.scanner.data.api.RfidServer
import com.rentflow.scanner.data.api.ScannerApi
import com.rentflow.scanner.data.api.SessionCreateRequest
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.rejectedByServer
import com.rentflow.scanner.data.db.requireSameOperation
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import com.rentflow.scanner.data.db.observeForOwner
import com.rentflow.scanner.data.db.observeCountForOwner
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.domain.model.DeviceLoan
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.EquipmentDetails
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.domain.model.ScanResult
import com.rentflow.scanner.domain.model.ScanSession
import com.rentflow.scanner.worker.SyncWorker
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.Flow
import java.time.Instant
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

private val CHECK_BEFORE_RETRY: String get() = text(R.string.before_trying_again_check_whether_entry)

enum class BookingOutcome { CONFIRMED, QUEUED }

/** What is being worked on; it settles most codes that belong to several devices. */
data class ScanWork(val projectId: String? = null, val expected: Set<String> = emptySet(), val bulk: Boolean = false)

data class ReturnScanItem(
    val equipment: Equipment,
    val conditionRating: Int,
    val conditionNotes: String,
    val quantity: Int = 1,
    val disposition: String = if (conditionRating == 5) "serviceable" else "damaged",
    val locationId: String? = null,
    val allocationId: String? = null,
)

internal fun EquipmentDto.toEquipment() = Equipment(
    id = id,
    barcode = barcode.orEmpty(),
    name = name,
    category = category_id ?: "",
    status = when (status.orEmpty().lowercase()) {
        "checked_out", "rented" -> EquipmentStatus.CHECKED_OUT
        "maintenance", "in_maintenance" -> EquipmentStatus.IN_MAINTENANCE
        "damaged" -> EquipmentStatus.DAMAGED
        "retired" -> EquipmentStatus.RETIRED
        "available" -> EquipmentStatus.AVAILABLE
        "in_transit" -> EquipmentStatus.IN_TRANSIT
        else -> EquipmentStatus.UNKNOWN
    },
    location = location_id,
    projectName = null,
    rfidTag = rfid_tag,
    imageUrl = null,
    loan = loan?.let { DeviceLoan(it.partner.orEmpty(), it.until, it.barcode?.ifBlank { null }, it.rfid_tag?.ifBlank { null }) },
)

internal fun EquipmentDto.details() = EquipmentDetails(serial_number?.trim()?.ifEmpty { null }, notes?.trim()?.ifEmpty { null },
    holds.orEmpty().filter { it.active != false }.map { it.reason?.trim().orEmpty() }.distinct())

internal fun ScanEventDto.toScanResult() = ScanResult(
    id = id,
    barcode = barcode,
    equipment = null,
    timestamp = runCatching { Instant.parse(timestamp).toEpochMilli() }.getOrDefault(0L),
    scanType = when (action) {
        "checkout", "adhoc_booking" -> com.rentflow.scanner.domain.model.ScanType.OUT
        "checkin" -> com.rentflow.scanner.domain.model.ScanType.IN
        "inventory_scan" -> com.rentflow.scanner.domain.model.ScanType.INVENTORY
        else -> com.rentflow.scanner.domain.model.ScanType.LOOKUP
    },
)

internal fun SessionDto.toScanSession() = ScanSession(
    id = id,
    type = when (session_type) {
        "checkout" -> com.rentflow.scanner.domain.model.ScanType.OUT
        "checkin" -> com.rentflow.scanner.domain.model.ScanType.IN
        else -> com.rentflow.scanner.domain.model.ScanType.INVENTORY
    },
    scannedItems = emptyList(),
    startedAt = runCatching { Instant.parse(started_at).toEpochMilli() }.getOrDefault(0L),
)

@Singleton
class ScannerRepository @Inject constructor(
    private val scannerApi: ScannerApi,
    private val pendingScanDao: PendingScanDao,
    private val bookingQueue: BookingQueue,
    private val tokenManager: TokenManager,
    @ApplicationContext private val context: Context,
    private val recovery: BookingRecovery,
) {
    suspend fun equipmentById(id: String): Result<Equipment> = runCatching {
        com.rentflow.scanner.data.api.requireUuid(id)
        val owner = tokenManager.currentOwner() ?: error(text(R.string.sign_in))
        val response = scannerApi.equipment(id, owner)
        check(response.isSuccessful) { text(R.string.item_could_not_loaded, response.code()) }
        val dto = response.body()?.data ?: error(text(R.string.incomplete_item_response))
        check(dto.id == id && tokenManager.currentOwner() == owner)
        dto.toEquipment().copy(details = dto.details())
    }
    suspend fun historyById(id: String): Result<List<ScanResult>> = runCatching {
        com.rentflow.scanner.data.api.requireUuid(id)
        val response = scannerApi.scanHistory(id)
        check(response.isSuccessful) { text(R.string.history_could_not_loaded) }
        (response.body()?.data ?: error(text(R.string.incomplete_history))).map { it.toScanResult() }
    }
    suspend fun resolveBarcode(barcode: String, work: ScanWork = ScanWork()): Result<Equipment> = resolveIdentifier(barcode, "barcode", work)
    suspend fun resolveRfid(epc: String, work: ScanWork = ScanWork()): Result<Equipment> = resolveIdentifier(epc, "rfid", work)
    private suspend fun resolveIdentifier(identifier: String, kind: String, work: ScanWork): Result<Equipment> {
        return try {
            val response = scannerApi.resolveBarcode(identifier, kind = kind, projectId = work.projectId)
            val shared = if (response.code() == 409) scanCandidates(409, response.errorBody()?.string()) else emptyList()
            if (response.code() == 404) Result.failure(com.rentflow.scanner.data.api.IdentifierNotFound())
            else if (shared.isNotEmpty()) equipmentById(chooseDevice(shared, work.expected, work.bulk))
            else if (!response.isSuccessful) Result.failure(Exception(text(R.string.lookup_failed, response.code())))
            else {
                val resolved = response.body()?.data ?: error(text(R.string.incomplete_lookup_response))
                if (!resolved.found) throw com.rentflow.scanner.data.api.IdentifierNotFound()
                val dto = resolved.equipment ?: error(text(R.string.incomplete_lookup_response))
                if (kind == "rfid") check(dto.hasCode(com.rentflow.scanner.data.api.canonicalEpc(identifier), true))
                Result.success(dto.toEquipment().copy(details = dto.details()))
            }
        } catch (e: CancellationException) { throw e }
        catch (e: Exception) { Result.failure(e) }
    }

    private fun deviceId(): String = android.provider.Settings.Secure.getString(
        context.contentResolver, android.provider.Settings.Secure.ANDROID_ID
    ) ?: "unknown-device"

    suspend fun createSession(type: String, projectId: String? = null): Result<ScanSession> {
        return try {
            val sessionType = when (type) { "out" -> "checkout"; "in" -> "checkin"; else -> type }
            val scope = recovery.requestOwner(kind = sessionType)
            val response = scannerApi.createSession(SessionCreateRequest(sessionType, projectId), scope.account, RfidServer(scope.server))
            check(recovery.requestOwner(kind = sessionType) == scope)
            response.body()?.data?.let { check(it.session_type == sessionType && it.id.isNotBlank() && it.project_id == projectId && it.tenant_id == scope.account.tenantId && it.started_by == scope.account.userId && it.status == "active") { text(R.string.session_response_does_not_match_booking) } }
            if (response.isSuccessful && response.body()?.data != null) {
                Result.success(response.body()!!.data!!.toScanSession())
            } else {
                Result.failure(refusal(response, text(R.string.session_could_not_started)))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    suspend fun endSession(sessionId: String): Result<ScanSession> {
        return try {
            val scope = recovery.requestOwner(sessionId)
            val response = scannerApi.endSession(sessionId, scope.account, RfidServer(scope.server))
            check(recovery.requestOwner(sessionId) == scope)
            response.body()?.data?.let { check(it.id == sessionId && it.tenant_id == scope.account.tenantId && it.started_by == scope.account.userId && it.status == "completed") { text(R.string.wrong_session_confirmed) }; recovery.validateEndedSession(it) }
            if (response.isSuccessful && response.body()?.data != null) {
                Result.success(response.body()!!.data!!.toScanSession())
            } else {
                Result.failure(refusal(response, text(R.string.session_could_not_finished)))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    suspend fun completeCheckout(sessionId: String, projectId: String, items: List<Equipment>, quantities: Map<String, Int> = emptyMap(), sources: Map<String, String?> = emptyMap(), serverUrl: String? = null): Result<BookingOutcome> {
        if (items.isEmpty()) return Result.failure(IllegalArgumentException(text(R.string.no_item_scanned)))
        if (items.any { (quantities[it.id] ?: 1) < 1 }) return Result.failure(IllegalArgumentException(text(R.string.invalid_issue_quantity)))
        return prepareBooking { owner -> items.map { newEvent(sessionId, it.label, "checkout", it.id, projectId, quantity = quantities[it.id] ?: 1, expectedOwner = owner, locationId = sources[it.id], sourceUnassigned = sources.containsKey(it.id) && sources[it.id] == null, serverUrl = serverUrl) } }
    }

    suspend fun completeCheckin(sessionId: String, projectId: String?, items: List<ReturnScanItem>, serverUrl: String? = null): Result<BookingOutcome> {
        if (items.isEmpty()) return Result.failure(IllegalArgumentException(text(R.string.no_item_scanned)))
        if (items.any { it.quantity < 1 }) return Result.failure(IllegalArgumentException(text(R.string.invalid_return_quantity)))
        return prepareBooking { owner -> items.map {
            newEvent(sessionId, it.equipment.label, "checkin", it.equipment.id, projectId,
                it.conditionRating, it.conditionNotes, it.quantity, it.disposition, owner, locationId = it.locationId, allocationId = it.allocationId, serverUrl = serverUrl)
        } }
    }

    private suspend fun newEvent(sessionId: String, barcode: String, action: String, equipmentId: String? = null,
                         projectId: String? = null, conditionRating: Int? = null, conditionNotes: String? = null,
                         quantity: Int = 1, disposition: String = if (action == "checkin") "serviceable" else "",
                         expectedOwner: QueueOwner? = tokenManager.currentOwner(), locationId: String? = null, sourceUnassigned: Boolean = false, allocationId: String? = null, serverUrl: String? = null): BulkScanEvent {
        val legacyId = UUID.nameUUIDFromBytes("$sessionId:$action:$barcode".toByteArray(Charsets.UTF_8)).toString()
        val owner = expectedOwner
        val legacy = owner?.let { pendingScanDao.getByEventId(legacyId, it.tenantId, it.userId) }
        check(owner == tokenManager.currentOwner()) { text(R.string.account_changed_booking_not_sent) }
        val eventId = if (equipmentId == null) legacyId else UUID.nameUUIDFromBytes("$sessionId:$action:equipment:$equipmentId".toByteArray(Charsets.UTF_8)).toString()
        val proposed = BulkScanEvent(eventId, deviceId(), barcode, action, Instant.now().toString(),
            equipmentId, projectId, conditionRating, conditionNotes, quantity, disposition, locationId, sourceUnassigned, allocationId, serverUrl)
        if (legacy != null) {
            val original = requireNotNull(legacy.canonicalEvent()) { text(R.string.saved_booking_needs_manual_check) }
            original.requireSameOperation(proposed.copy(event_id = legacyId,
                disposition = if (action == "checkin") disposition else original.disposition))
            return original
        }
        return proposed
    }

    private suspend fun prepareBooking(events: suspend (QueueOwner) -> List<BulkScanEvent>): Result<BookingOutcome> {
        val owner = tokenManager.currentOwner() ?: return Result.failure(IllegalStateException(text(R.string.sign_in_required)))
        return try { submitBooking(recovery.canonical(events(owner)), owner) }
        catch (e: CancellationException) { throw e }
        catch (e: Exception) { Result.failure(e) }
    }

    private suspend fun submitBooking(events: List<BulkScanEvent>, owner: QueueOwner): Result<BookingOutcome> {
        val result = bookingQueue.submit(events, owner)
        if (result.getOrNull() == BookingOutcome.QUEUED) SyncWorker.enqueue(context)
        return result
    }

    /** Sends what is waiting as soon as possible. */
    fun sendQueued() = SyncWorker.enqueue(context)

    fun observePendingCount(): Flow<Int> = pendingScanDao.observeCountForOwner(tokenManager.ownerFlow)
    fun observePendingScans() = pendingScanDao.observeForOwner(tokenManager.ownerFlow)
    fun observeUnownedCount(): Flow<Int> = pendingScanDao.observeUnownedCount()

    suspend fun retryPendingScan(id: Long): Result<Unit> = guarded(text(R.string.retry_not_possible)) {
        val owner = tokenManager.currentOwner() ?: error(text(R.string.sign_in))
        val row = pendingScanDao.getById(id) ?: error(text(R.string.entry_no_longer_exists))
        recovery.settleParked()
        // Once its booking is closed, a refused position may already have been booked anew.
        check(!row.rejectedByServer() || row.eventId?.let(recovery::holds) == true) {
            text(R.string.booking_rejected_item_closed_book_item)
        }
        pendingScanDao.resetRetry(id, owner.tenantId, owner.userId)
        SyncWorker.enqueue(context)
    }

    /** Only entries that certainly did not reach the stock may be removed, and only by an explicit decision. */
    suspend fun deletePendingScan(id: Long): Result<Unit> = guarded(text(R.string.entry_could_not_removed)) {
        val owner = tokenManager.currentOwner() ?: error(text(R.string.sign_in))
        recovery.settleParked()
        val row = pendingScanDao.getById(id) ?: error(text(R.string.entry_no_longer_exists))
        check(row.eventId == null || !recovery.holds(row.eventId)) {
            text(R.string.item_belongs_open_issue_or_return)
        }
        check(pendingScanDao.deleteById(id, owner.tenantId, owner.userId) == 1) {
            text(R.string.result_on_server_unclear_check_again)
        }
    }

    suspend fun createProject(request: CreateProjectRequest): Result<ProjectCreated> = guarded(text(R.string.project_could_not_created), CHECK_BEFORE_RETRY) {
        val response = scannerApi.createProject(request)
        if (!response.isSuccessful) throw refusal(response, text(R.string.project_could_not_created))
        response.body()?.data?.takeIf { it.id.isNotBlank() } ?: error(text(R.string.project_response_incomplete_check_project_list))
    }

    suspend fun searchCustomers(query: String): Result<List<CustomerDto>> = guarded(text(R.string.customer_search_failed)) {
        val response = scannerApi.searchCustomers(query)
        if (!response.isSuccessful) throw refusal(response, text(R.string.customer_search_failed))
        response.body()?.data ?: error(text(R.string.customer_response_incomplete))
    }

    suspend fun createCustomer(request: CreateCustomerRequest): Result<CustomerDto> = guarded(text(R.string.customer_could_not_created), CHECK_BEFORE_RETRY) {
        val response = scannerApi.createCustomer(request)
        if (!response.isSuccessful) throw refusal(response, text(R.string.customer_could_not_created))
        response.body()?.data?.takeIf { it.id.isNotBlank() } ?: error(text(R.string.customer_response_incomplete_check_customer_list))
    }

    private fun refusal(response: retrofit2.Response<*>, fallback: String): Exception =
        if (response.code() == 403) IllegalStateException(text(R.string.your_account_does_not_have_permission, fallback))
        else authFailure(response.code(), response.errorBody()?.string(), "$fallback (${response.code()})")

    private suspend fun <T> guarded(what: String, hint: String = "", block: suspend () -> T): Result<T> = try { Result.success(block()) }
    catch (e: CancellationException) { throw e }
    catch (_: java.io.IOException) { Result.failure(IllegalStateException(text(R.string.server_not_reachable_or_response_lost, what, hint))) }
    catch (e: Exception) { Result.failure(e) }

    suspend fun uploadSignature(sessionId: String, signatureBase64: String): Result<Unit> {
        return try {
            val scope = recovery.requestOwner(sessionId)
            val response = scannerApi.uploadSignature(sessionId, mapOf("signature_data" to signatureBase64), scope.account, RfidServer(scope.server))
            check(recovery.requestOwner(sessionId) == scope)
            if (response.isSuccessful) Result.success(Unit)
            else Result.failure(refusal(response, text(R.string.signature_could_not_sent)))
        } catch (e: Exception) {
            Result.failure(e)
        }
    }
}
