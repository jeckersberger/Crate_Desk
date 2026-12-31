package com.rentflow.scanner.data.repository

import com.google.gson.JsonArray
import com.google.gson.JsonObject
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.requireSameOperation
import com.rentflow.scanner.i18n.text
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.time.Instant
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

/** Matches the scanner authority's UUIDv5 OID namespace; client IDs are not server row IDs. */
fun persistedScanEventId(tenant: String, clientEventId: String): String {
    val namespace = UUID.fromString("6ba7b812-9dad-11d1-80b4-00c04fd430c8")
    val bytes = ByteBuffer.allocate(16).putLong(namespace.mostSignificantBits).putLong(namespace.leastSignificantBits).array()
    val digest = MessageDigest.getInstance("SHA-1").digest(bytes + "$tenant:$clientEventId".toByteArray(Charsets.UTF_8))
    digest[6] = ((digest[6].toInt() and 15) or 80).toByte(); digest[8] = ((digest[8].toInt() and 63) or 128).toByte()
    val buffer = ByteBuffer.wrap(digest)
    return UUID(buffer.long, buffer.long).toString()
}

fun ReturnPhotoReceipt.verify(photo: ReturnPhotoUpload) {
    val event = requireNotNull(photo.event)
    check(id == photo.id && event_id == photo.serverEventId && tenant_id == photo.owner.account.tenantId &&
        uploaded_by == photo.owner.account.userId && equipment_id == event.equipment_id && project_id == event.project_id &&
        session_id == null && allocation_id == event.allocation_id && sha256 == photo.hash && byte_size == photo.size &&
        content_type == photo.contentType && width == photo.width && height == photo.height &&
        condition_rating == event.condition_rating && condition_notes == event.condition_notes.orEmpty() &&
        disposition == event.disposition.orEmpty() && quantity == event.quantity &&
        Instant.parse(occurred_at) == Instant.parse(event.timestamp).truncatedTo(java.time.temporal.ChronoUnit.MICROS) && created_at.isNotBlank()) { text(R.string.photo_receipt_does_not_match_confirmed) }
    Instant.parse(created_at)
}

private val BOOKING_KINDS = listOf("checkout", "checkin")

/** Devices of the booking with their pictures; an issue keeps the pictures beside its list of devices. */
internal fun BookingWorkspace.photographed(): List<Pair<JsonObject, JsonArray>> =
    state.getAsJsonArray("scannedItems")?.map { it.asJsonObject }.orEmpty().mapNotNull { row ->
        if (kind == "checkin") row.getAsJsonArray("photos")?.let { row.getAsJsonObject("equipment") to it }
        else state.get("photos")?.takeIf { it.isJsonObject }?.asJsonObject?.getAsJsonArray(row["id"].asString)?.let { row to it }
    }

@Singleton
class ReturnPhotoRepository @Inject constructor(private val workspaces: BookingWorkspaceJournal,
    private val journal: ReturnPhotoJournal, private val files: ReturnPhotoFiles, private val dao: PendingScanDao,
    private val recovery: BookingRecovery, private val api: ReturnPhotoApi) {
    private val mutex = Mutex()
    val changes get() = journal.changes

    suspend fun photos(): List<ReturnPhotoUpload> = mutex.withLock {
        val scope = recovery.owner(); discover(scope)
        check(recovery.owner() == scope) { text(R.string.account_or_server_changed) }
        journal.all().filter { it.owner == scope }
    }
    suspend fun uploadPending(): List<ReturnPhotoUpload> = mutex.withLock {
        val scope = recovery.owner(); discover(scope)
        for (photo in journal.all().filter { it.owner == scope && it.receipt == null }) {
            check(recovery.owner() == scope) { text(R.string.account_or_server_changed_photos_stay) }
            var pending = photo
            try {
                check(journal.all().count { it.owner == scope && it.session == photo.session && it.equipment == photo.equipment } <= 5) { text(R.string.more_than_five_photos_per_item) }
                val event = requireNotNull(photo.event) { text(R.string.confirmed_booking_photo_missing) }
                val row = dao.getByEventId(event.event_id, scope.account.tenantId, scope.account.userId)
                check(row?.acknowledged == true) { text(R.string.photo_waiting_confirmed_return_do_not) }
                requireNotNull(row.canonicalEvent()).requireSameOperation(event)
                val content = files.read(photo.uri).also { it.validate() }
                if (photo.hash == null) {
                    pending = photo.copy(hash = content.hash, contentType = content.contentType, size = content.bytes.size.toLong(), width = content.width, height = content.height)
                    journal.save(pending) // Persist exact file identity before the first byte is sent.
                } else check(photo.hash == content.hash && photo.size == content.bytes.size.toLong() && photo.contentType == content.contentType &&
                    photo.width == content.width && photo.height == content.height) { text(R.string.saved_photo_file_changed_restore_original) }
                check(recovery.owner() == scope) { text(R.string.account_or_server_changed) }
                val response = api.upload(requireNotNull(pending.serverEventId), pending.id,
                    content.bytes.toRequestBody(content.contentType.toMediaType()), scope.account, RfidServer(scope.server))
                check(recovery.owner() == scope) { text(R.string.account_or_server_changed_response_checked) }
                check(response.code() == 200 || response.code() == 201) { text(R.string.photo_not_confirmed_http_try_saved, response.code()) }
                val receipt = requireNotNull(response.body()?.data) { text(R.string.photo_receipt_missing) }
                receipt.verify(pending)
                journal.save(pending.copy(receipt = receipt, error = null))
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { journal.save(pending.copy(error = e.message ?: text(R.string.photo_not_confirmed))) }
        }
        check(recovery.owner() == scope) { text(R.string.account_or_server_changed) }
        journal.all().filter { it.owner == scope }
    }

    private suspend fun discover(scope: RfidOwner) {
        val sources = synchronized(workspaces) { (workspaces.archives() + BOOKING_KINDS.mapNotNull(workspaces::read))
            .filter { it.kind in BOOKING_KINDS && it.owner == scope && (it.frozenIds.isNotEmpty() || it.released) }.distinctBy { it.sessionId } }
        val existing = journal.all().associateBy { it.id }.toMutableMap()
        for (workspace in sources) {
            for ((item, photos) in workspace.photographed()) {
                val equipment = item["id"].asString
                val candidate = workspace.events?.singleOrNull { it.equipment_id == equipment }
                val clientId = candidate?.event_id ?: UUID.nameUUIDFromBytes("${workspace.sessionId}:${workspace.kind}:equipment:$equipment".toByteArray(Charsets.UTF_8)).toString()
                val saved = dao.getByEventId(clientId, scope.account.tenantId, scope.account.userId)
                val event = saved?.canonicalEvent()?.takeIf { it.action == workspace.kind && it.equipment_id == equipment && it.project_id == rowProject(workspace) && it.server_url == scope.server }
                if (candidate != null && event != null) candidate.requireSameOperation(event)
                photos.forEachIndexed { index, uri ->
                    val id = UUID.nameUUIDFromBytes("${scope.server}:${scope.account.tenantId}:${scope.account.userId}:${workspace.sessionId}:$equipment:$index:${uri.asString}".toByteArray(Charsets.UTF_8)).toString()
                    val prior = existing[id]
                    if (workspace.released && clientId !in workspace.frozenIds) {
                        // This position was refused; there is no booking the photo could belong to.
                        if (prior != null && prior.receipt == null) { journal.remove(id); existing.remove(id) }
                        return@forEachIndexed
                    }
                    val equipmentName = item.get("name")?.takeUnless { it.isJsonNull }?.asString
                    val projectName = workspace.state.getAsJsonObject("selectedProject")?.get("name")?.takeUnless { it.isJsonNull }?.asString
                    if (prior == null || prior.event == null && event != null || prior.equipmentName == null && equipmentName != null) {
                        val next = (prior ?: ReturnPhotoUpload(id, scope, workspace.sessionId, equipment, uri.asString, null, null)).copy(
                            event = event ?: prior?.event, equipmentName = equipmentName ?: prior?.equipmentName, projectName = projectName ?: prior?.projectName, serverEventId = (event ?: prior?.event)?.let { persistedScanEventId(scope.account.tenantId, it.event_id) },
                            error = if (photos.size() > 5) text(R.string.more_than_five_photos_check_assignment) else if (event == null || saved?.acknowledged != true) text(R.string.photo_waiting_confirmed_return) else null)
                        journal.save(next); existing[id] = next
                    }
                }
            }
        }
    }
    private fun rowProject(workspace: BookingWorkspace): String? = workspace.state.getAsJsonObject("selectedProject")?.get("id")?.asString
}
