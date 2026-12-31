package com.rentflow.scanner.data.repository

import android.content.Context
import android.net.Uri
import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.rejectedByServer
import com.rentflow.scanner.data.db.requireSameOperation
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.*
import java.io.File
import java.lang.reflect.Type
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

data class BookingWorkspace(val owner: RfidOwner, val kind: String, val sessionId: String,
    val state: JsonObject, val frozenIds: List<String> = emptyList(), val events: List<BulkScanEvent>? = null,
    val confirmed: Boolean = false, val finished: Boolean = false, @com.google.gson.annotations.JsonAdapter(BookingObjectAdapter::class) val frozenState: JsonObject? = null, val signature: String? = null, val signatureConfirmed: Boolean = false,
    /** Closed after a definitive refusal; [frozenIds] then only names the positions that were booked. */
    val released: Boolean = false,
    /** Set aside while the server was unreachable; the queue sends it and the next booking may start. */
    val parked: Boolean = false) {
    /** Nothing of this booking reached the stock, so there is neither a protocol nor a photo to send. */
    val withoutBooking: Boolean get() = released && frozenIds.isEmpty()
}
class BookingObjectAdapter : TypeAdapter<JsonObject>() {
    override fun write(out: com.google.gson.stream.JsonWriter, value: JsonObject?) { com.google.gson.internal.Streams.write(value ?: JsonNull.INSTANCE, out) }
    override fun read(input: com.google.gson.stream.JsonReader): JsonObject = JsonParser.parseReader(input).asJsonObject
}
class BookingUriAdapter : JsonSerializer<Uri>, JsonDeserializer<Uri> {
    override fun serialize(value: Uri, type: Type, context: JsonSerializationContext): JsonElement = JsonPrimitive(value.toString())
    override fun deserialize(value: JsonElement, type: Type, context: JsonDeserializationContext): Uri = Uri.parse(value.asString)
}
@Singleton
class BookingWorkspaceJournal @Inject constructor(@ApplicationContext private val context: Context) {
    private val prefs = context.getSharedPreferences("booking_workspaces", Context.MODE_PRIVATE)
    val gson: Gson = GsonBuilder().serializeNulls().registerTypeHierarchyAdapter(Uri::class.java, BookingUriAdapter()).create()
    private val updates = MutableStateFlow(0L)
    val changes: StateFlow<Long> = updates
    fun read(kind: String): BookingWorkspace? = prefs.getString(kind, null)?.let { gson.fromJson(it, BookingWorkspace::class.java) }
    fun save(value: BookingWorkspace) { check(prefs.edit().putString(value.kind, gson.toJson(value)).commit()) { text(R.string.booking_could_not_saved_safely) }; updates.value++ }
    fun clear(kind: String) { check(prefs.edit().remove(kind).commit()); updates.value++ }
    fun archive(value: BookingWorkspace) { check(prefs.edit().putString("archive:${value.kind}:${value.sessionId}", gson.toJson(value)).commit()) }
    fun archives(): List<BookingWorkspace> = prefs.all.filterKeys { it.startsWith("archive:") }.values.filterIsInstance<String>().map { gson.fromJson(it, BookingWorkspace::class.java) }
    fun retainPhoto(uri: Uri): Uri {
        val directory = File(context.filesDir, "booking_photos"); check(directory.isDirectory || directory.mkdirs())
        val target = File(directory, "${UUID.randomUUID()}.jpg")
        context.contentResolver.openInputStream(uri).use { input -> requireNotNull(input); target.outputStream().use { input.copyTo(it) } }
        return Uri.fromFile(target)
    }
}
@Singleton
class BookingRecovery @Inject constructor(private val journal: BookingWorkspaceJournal, private val tokens: TokenManager,
    private val settings: SettingsDataStore, private val dao: PendingScanDao, private val protocols: BookingProtocolJournal) {
    val changes get() = journal.changes
    val ownerChanges: Flow<RfidOwner?> get() = combine(settings.serverUrl, tokens.ownerFlow) { server, account -> account?.let { RfidOwner(server.trimEnd('/'), it) } }.distinctUntilChanged()
    suspend fun owner() = RfidOwner(settings.serverUrl.first().trimEnd('/'), tokens.currentOwner() ?: error(text(R.string.sign_in)))
    private suspend fun verify(expected: RfidOwner) { check(owner() == expected) { text(R.string.saved_booking_belongs_original_server_account) } }
    suspend fun restore(kind: String): BookingWorkspace? {
        val saved = journal.read(kind)
        if (saved == null || saved.finished) {
            val scope = owner()
            val parked = parked(scope).flatMap { it.frozenIds }.toSet()
            check(dao.getUnacknowledged(scope.account.tenantId, scope.account.userId).none { it.eventId !in parked && !it.rejectedByServer() && (it.scanType == kind || it.scanType == if (kind == "checkout") "out" else "in") }) {
                text(R.string.there_earlier_open_booking_without_draft)
            }
            return synchronized(journal) { check(journal.read(kind) == saved) { text(R.string.booking_has_changed_in_meantime_open) }; null }
        }
        verify(saved.owner)
        if (saved.frozenIds.isNotEmpty()) {
            val rows = saved.frozenIds.map { dao.getByEventId(it, saved.owner.account.tenantId, saved.owner.account.userId) }
            if (!saved.confirmed && rows.all { it?.acknowledged == true }) return synchronized(journal) {
                val current = latest(saved)
                if (current.finished) null else current.copy(confirmed = true).also(journal::save)
            }
        }
        return synchronized(journal) { latest(saved).takeUnless { it.finished } }
    }
    fun <T> decode(workspace: BookingWorkspace, type: Class<T>): T = journal.gson.fromJson(workspace.state, type)
    fun save(kind: String, sessionId: String, owner: RfidOwner, state: Any) = synchronized(journal) {
        check(tokens.currentOwner() == owner.account) { text(R.string.account_changed_original_booking_kept) }
        val prior = journal.read(kind)
        check(prior == null || prior.finished || (prior.owner == owner && prior.sessionId == sessionId)) { text(R.string.continue_saved_booking_or_discard_draft) }
        check(prior?.finished != true || prior.sessionId != sessionId) { text(R.string.finished_session_cannot_opened_as_draft) }
        val payload = journal.gson.toJsonTree(state).asJsonObject
        prior?.takeUnless { it.finished }?.frozenState?.let { frozen ->
            // Bookings sent before an app update do not know the pictures of an issue yet.
            (listOf("sessionId", "selectedProject", "scannedItems", "quantities", "sources", "locationOwner") + listOf("photos").filter(frozen::has)).forEach { key ->
                check(frozenValue(frozen[key]) == frozenValue(payload[key])) { text(R.string.booking_that_already_sent_cannot_changed) }
            }
        }
        journal.save(if (prior != null && !prior.finished) prior.copy(state = payload) else BookingWorkspace(owner, kind, sessionId, payload))
    }
    /** The project is identified by its ID; other project fields may change with an app update. */
    private fun frozenValue(value: JsonElement?): JsonElement? =
        value?.takeIf { it.isJsonObject }?.asJsonObject?.takeIf { it.has("id") && it.has("status") }?.get("id") ?: value
    suspend fun freeze(kind: String, sessionId: String, equipmentIds: List<String>) {
        val saved = journal.read(kind) ?: error(text(R.string.save_booking_first)); verify(saved.owner); require(saved.sessionId == sessionId)
        val ids = equipmentIds.map { UUID.nameUUIDFromBytes("$sessionId:$kind:equipment:$it".toByteArray(Charsets.UTF_8)).toString() }
        require(ids.isNotEmpty() && ids.distinct().size == ids.size)
        synchronized(journal) {
            val current = latest(saved); check(!current.finished)
            check(current.frozenIds.isEmpty() || current.frozenIds == ids) { text(R.string.booking_already_sent_with_other_items) }
            journal.save(current.copy(frozenIds = ids, frozenState = current.frozenState ?: current.state.deepCopy()))
        }
        // An explicit continuation retries uncertain rows with their original identity.
        ids.forEach { id -> dao.getByEventId(id, saved.owner.account.tenantId, saved.owner.account.userId)?.let {
            if (!it.acknowledged) dao.resetRetry(it.id, saved.owner.account.tenantId, saved.owner.account.userId)
        } }
    }
    suspend fun replaceSession(kind: String, original: String, sessionId: String) {
        val saved = journal.read(kind) ?: error(text(R.string.draft_missing)); verify(saved.owner)
        synchronized(journal) {
            val current = latest(saved); require(current.sessionId == original && current.frozenIds.isEmpty() && !current.finished)
            val payload = current.state.deepCopy().apply { addProperty("sessionId", sessionId) }
            journal.save(current.copy(sessionId = sessionId, state = payload))
        }
    }
    suspend fun canonical(events: List<BulkScanEvent>): List<BulkScanEvent> {
        val kind = events.first().action
        val saved = journal.read(kind) ?: return events // Non-workspace legacy callers retain their existing Room contract.
        if (saved.finished) return events
        verify(saved.owner)
        return synchronized(journal) {
            val current = latest(saved); check(!current.finished)
            check(current.frozenIds == events.map { it.event_id }) { text(R.string.new_booking_not_possible_while_another) }
            if (current.events != null) { current.events.zip(events).forEach { (a, b) -> a.requireSameOperation(b) }; current.events }
            else { journal.save(current.copy(events = events)); events }
        }
    }
    suspend fun discard(kind: String) {
        val saved = journal.read(kind) ?: return; verify(saved.owner)
        synchronized(journal) {
            check(latest(saved).frozenIds.isEmpty()) { text(R.string.check_sent_booking_again_do_not) }
            journal.clear(kind)
        }
    }
    /** True while a position belongs to a booking that is still open on this device. */
    fun holds(eventId: String): Boolean = (listOf("checkout", "checkin").mapNotNull(journal::read) + journal.archives().filter { it.parked })
        .any { !it.finished && eventId in it.frozenIds }
    private fun parked(scope: RfidOwner) = synchronized(journal) { journal.archives() }.filter { it.parked && !it.finished && it.owner == scope }
    /** True if every position is safely in the queue and none was refused, so nothing is lost by moving on. */
    suspend fun parkable(kind: String): Boolean {
        val saved = journal.read(kind)?.takeUnless { it.finished || it.confirmed || it.frozenIds.isEmpty() } ?: return false
        verify(saved.owner)
        return rows(saved).all { (_, row) -> row != null && !row.failed }
    }
    /** Sets the booking aside. The queue sends it, protocol and photos follow; its content stays unchangeable. */
    suspend fun park(kind: String) {
        check(parkable(kind)) { text(R.string.booking_has_changed_in_meantime_open) }
        val saved = journal.read(kind) ?: error(text(R.string.booking_missing))
        synchronized(journal) {
            val current = latest(saved); check(!current.finished && current.frozenIds == saved.frozenIds) { text(R.string.booking_has_changed_in_meantime_open) }
            journal.archive(current.copy(parked = true)); journal.clear(kind)
        }
    }
    /** Closes parked bookings the server has decided on; refused positions stay in the queue with their reason. */
    suspend fun settleParked() {
        val scope = owner()
        for (saved in parked(scope)) {
            val rows = rows(saved)
            if (rows.any { (_, row) -> row == null || !row.acknowledged && !row.rejectedByServer() }) continue
            val booked = rows.filter { it.second?.acknowledged == true }.map { it.first }
            val complete = booked.size == rows.size
            verify(scope)
            synchronized(journal) { journal.archive(saved.copy(finished = true, confirmed = complete, released = !complete,
                frozenIds = booked, events = saved.events?.filter { it.event_id in booked })) }
            if (booked.isEmpty()) protocols.removeOpen(protocolKey(saved.owner, saved.kind, saved.sessionId))
        }
    }
    private suspend fun rows(saved: BookingWorkspace) = saved.frozenIds.map { id ->
        id to dao.getByEventId(id, saved.owner.account.tenantId, saved.owner.account.userId)
    }
    /** All positions are decided and at least one was definitively refused. */
    suspend fun releasable(kind: String): Boolean {
        val saved = journal.read(kind)?.takeUnless { it.finished } ?: return false
        verify(saved.owner)
        val rows = rows(saved)
        return rows.any { it.second?.rejectedByServer() == true } &&
            rows.all { (_, row) -> row != null && (row.acknowledged || row.rejectedByServer()) }
    }
    /**
     * Closes a refused booking so that work can continue. Booked positions keep their protocol; refused
     * ones stay visible in the pending list with the reason until they are removed there.
     */
    suspend fun releaseRejected(kind: String): Int {
        check(releasable(kind)) { text(R.string.server_has_not_decided_on_all) }
        val saved = journal.read(kind) ?: error(text(R.string.booking_missing))
        val booked = rows(saved).filter { it.second?.acknowledged == true }.map { it.first }
        synchronized(journal) {
            val current = latest(saved); check(!current.finished && current.frozenIds == saved.frozenIds) { text(R.string.booking_has_changed_in_meantime_open) }
            val closed = current.copy(finished = true, released = true, frozenIds = booked, events = current.events?.filter { it.event_id in booked })
            journal.archive(closed); journal.save(closed)
        }
        if (booked.isEmpty()) protocols.removeOpen(protocolKey(saved.owner, saved.kind, saved.sessionId))
        return booked.size
    }
    suspend fun finish(kind: String) {
        val saved = restore(kind) ?: return
        synchronized(journal) {
            val current = latest(saved); check(protocols.confirmed(current.owner, current.kind, current.sessionId)) { text(R.string.handover_record_not_confirmed_yet) }; check(current.confirmed) { text(R.string.booking_not_fully_confirmed_yet) }
            journal.archive(current.copy(finished = true))
            journal.save(current.copy(finished = true)) // Keep photo references and audit context; never claim they were uploaded.
        }
    }
    private fun latest(expected: BookingWorkspace): BookingWorkspace = (journal.read(expected.kind) ?: error(text(R.string.booking_has_changed))).also {
        check(it.sessionId == expected.sessionId && it.owner == expected.owner && tokens.currentOwner() == it.owner.account) { text(R.string.booking_or_account_has_changed_in) }
    }
    suspend fun current(kind: String, sessionId: String): Boolean = runCatching {
        val saved = journal.read(kind) ?: error(text(R.string.draft_missing))
        verify(saved.owner)
        synchronized(journal) { latest(saved).let { it.sessionId == sessionId && !it.finished } }
    }.getOrDefault(false)
    suspend fun requestOwner(sessionId: String? = null, kind: String? = null): RfidOwner {
        val scope = owner()
        if (kind != null) journal.read(kind)?.takeUnless { it.finished }?.let { verify(it.owner) }
        if (sessionId != null) listOf("checkout", "checkin").mapNotNull(journal::read).find { it.sessionId == sessionId }?.let { verify(it.owner) }
        return scope
    }
    fun validateEndedSession(response: com.rentflow.scanner.data.api.SessionDto) {
        val workspace = listOf("checkout", "checkin").mapNotNull(journal::read).find { it.sessionId == response.id } ?: return
        check(response.session_type == workspace.kind && response.project_id == workspace.state["selectedProject"].asJsonObject["id"].asString) { text(R.string.session_response_does_not_belong_saved) }
    }
    fun signature(kind: String, sessionId: String, bitmap: android.graphics.Bitmap?) {
        if (bitmap == null) {
            // A signature given for an earlier selection must not be attached to a changed one.
            synchronized(journal) { journal.read(kind)?.takeIf { it.sessionId == sessionId && !it.finished && it.frozenIds.isEmpty() && it.signature != null }
                ?.let { journal.save(latest(it).copy(signature = null, signatureConfirmed = false)) } }
            return
        }
        val stream = java.io.ByteArrayOutputStream()
        check(bitmap.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, stream))
        require(stream.size() <= 512 * 1024) { text(R.string.signature_larger_than_512_kib) }
        val encoded = android.util.Base64.encodeToString(stream.toByteArray(), android.util.Base64.NO_WRAP)
        synchronized(journal) {
            val current = journal.read(kind) ?: error(text(R.string.draft_missing))
            check(latest(current).sessionId == sessionId && !current.finished && current.frozenIds.isEmpty()) { text(R.string.send_saved_signature_again_unchanged) }
            journal.save(current.copy(signature = encoded, signatureConfirmed = false))
        }
    }
    suspend fun sendSignature(kind: String, sessionId: String, repository: ScannerRepository) {
        val saved = journal.read(kind) ?: error(text(R.string.draft_missing)); verify(saved.owner)
        check(saved.sessionId == sessionId)
        if (saved.signature == null || saved.signatureConfirmed) return
        repository.uploadSignature(sessionId, saved.signature).getOrThrow()
        verify(saved.owner)
        synchronized(journal) { val current = latest(saved); check(current.signature == saved.signature); journal.save(current.copy(signatureConfirmed = true)) }
    }
    suspend fun archivedPhotoCount(): Int {
        val scope = owner()
        return journal.archives().filter { it.owner == scope }.sumOf { workspace -> workspace.photographed().sumOf { it.second.size() } }
    }
    fun retainPhoto(uri: Uri) = journal.retainPhoto(uri)
}
