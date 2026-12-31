package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.Base64
import java.util.UUID

class BookingProtocolRepositoryTest {
    private val owner = RfidOwner("https://warehouse.invalid", QueueOwner("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"))
    private var current = owner
    private val events = listOf("33333333-3333-4333-8333-333333333333", "33333333-3333-4333-8333-333333333334").mapIndexed { i, id ->
        BulkScanEvent(id, "device", "BAR$i", "checkin", "2026-09-28T12:00:00Z", equipment_id = "44444444-4444-4444-8444-44444444444$i",
            project_id = "55555555-5555-4555-8555-555555555555", condition_rating = 2, condition_notes = "Scratch", quantity = i + 1,
            disposition = "damaged", server_url = owner.server)
    }
    private val png = Base64.getDecoder().decode("iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAC0lEQVR4nGNgQAcAABIAAXfx+gAAAAAASUVORK5CYII=")
    private val signature = Base64.getEncoder().encodeToString(png)
    private val gson = Gson()
    private val saved = mutableMapOf<String, String>()
    private val journal = mockk<BookingProtocolJournal>().also {
        every { it.all() } answers { saved.values.map { gson.fromJson(it, BookingProtocol::class.java) } }
        every { it.save(any()) } answers { val p = firstArg<BookingProtocol>(); saved[p.key] = gson.toJson(p) }
    }
    private val workspaces = mockk<BookingWorkspaceJournal>()
    private val recovery = mockk<BookingRecovery>().also { coEvery { it.owner() } answers { current } }
    private val dao = BookingQueueTest.MemoryQueue()
    private val api = mockk<BookingProtocolApi>()
    private fun repo() = BookingProtocolRepository(workspaces, journal, dao, recovery, api)
    private suspend fun fixture(ackCount: Int = 2, archive: Boolean = false) {
        dao.stageBookings(events, owner.account)
        dao.acknowledge(events.take(ackCount).map { it.event_id }, owner.account.tenantId, owner.account.userId)
        val state = JsonParser.parseString("""{"selectedProject":{"id":"${events[0].project_id}","name":"Tour"}}""").asJsonObject
        val workspace = BookingWorkspace(owner, "checkin", "local-original", state, events.map { it.event_id }, events,
            confirmed = ackCount == 2, finished = archive, signature = signature)
        every { workspaces.read("checkout") } returns null
        every { workspaces.read("checkin") } returns if (archive) null else workspace
        every { workspaces.archives() } returns if (archive) listOf(workspace) else emptyList()
    }
    private fun receipt(protocol: BookingProtocol = journal.all().single()): JsonObject {
        val request = protocol.request!!
        val session = JsonObject().apply {
            addProperty("id", protocol.remoteSession); addProperty("tenant_id", owner.account.tenantId)
            addProperty("started_by", owner.account.userId); addProperty("session_type", "checkin"); addProperty("project_id", request.project_id)
            addProperty("status", "completed"); addProperty("items_count", 3); addProperty("signature_data", signature)
            addProperty("started_at", "2026-09-28T12:00:00Z"); addProperty("ended_at", "2026-09-28T12:01:00Z"); addProperty("created_at", "2026-09-28T12:00:00Z")
        }
        val rows = JsonArray().apply { protocol.events!!.forEach { event -> add(JsonObject().apply {
            addProperty("id", persistedScanEventId(owner.account.tenantId, event.event_id)); addProperty("tenant_id", owner.account.tenantId)
            addProperty("user_id", owner.account.userId); addProperty("device_id", event.device_id); addProperty("barcode", event.barcode)
            addProperty("action", event.action); addProperty("project_id", event.project_id); addProperty("equipment_id", event.equipment_id)
            addProperty("quantity", event.quantity); addProperty("stock_revision", 1); addProperty("disposition", event.disposition)
            addProperty("condition_rating", event.condition_rating); addProperty("condition_notes", event.condition_notes); addProperty("timestamp", event.timestamp)
            add("from_location_id", JsonNull.INSTANCE); add("to_location_id", JsonNull.INSTANCE)
        }) } }
        val manifest = JsonObject().apply { add("session", session); add("events", rows); addProperty("finalized_at", "2026-09-28T12:01:00Z"); addProperty("signature_sha256", protocolSha(png)) }
        return manifest.deepCopy().apply { addProperty("manifest_json", manifest.toString()); addProperty("sha256", protocolSha(manifest.toString().toByteArray())); add("photos", JsonArray()) }
    }
    @Test fun offlineSignedManifestSurvivesLostResponseAndRestartWithoutRenamingStockIds() = runTest {
        fixture()
        val requests = mutableListOf<FinalizeBookingRequest>(); val ids = mutableListOf<String>()
        coEvery { api.finalize(any(), capture(requests), owner.account, RfidServer(owner.server)) } coAnswers {
            ids += firstArg<String>()
            assertEquals(requests.last(), journal.all().single().request)
            throw IOException("accepted response lost")
        }
        assertTrue(runCatching { repo().finalize("checkin", "local-original") }.isFailure)
        coEvery { api.finalize(any(), capture(requests), owner.account, RfidServer(owner.server)) } coAnswers {
            ids += firstArg<String>(); Response.success(ApiResponse(receipt(), null))
        }
        val confirmed = repo().finalize("checkin", "local-original")
        assertNotNull(confirmed.receipt); assertEquals("local-original", confirmed.originalSession)
        assertEquals(ids.first(), ids.last()); UUID.fromString(ids.first())
        assertEquals(requests.first(), requests.last()); assertEquals(signature, requests.last().signature_data)
        assertEquals(events.map { it.event_id }, confirmed.events!!.map { it.event_id })
        repo().finalize("checkin", "local-original")
        coVerify(exactly = 2) { api.finalize(any(), any(), any(), any()) }
    }
    @Test fun partialAcknowledgementCannotFinalizeAndLaterAckUsesOriginalSet() = runTest {
        fixture(1)
        assertTrue(runCatching { repo().finalize("checkin", "local-original") }.isFailure)
        coVerify(exactly = 0) { api.finalize(any(), any(), any(), any()) }
        assertNull(journal.all().single().request)
        dao.acknowledge(events.map { it.event_id }, owner.account.tenantId, owner.account.userId)
        coEvery { api.finalize(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(), null)) }
        assertNotNull(repo().finalize("checkin", "local-original").receipt)
    }
    @Test fun finishedArchiveCanFinalizeButMissingOriginalAckRemainsVisible() = runTest {
        fixture(archive = true)
        coEvery { api.finalize(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(), null)) }
        assertNotNull(repo().retryPending().single().receipt)
        assertEquals(0, dao.getPending(owner.account.tenantId, owner.account.userId).size)
    }
    @Test fun lateOwnerOrServerChangeCannotAcceptAndForeignArchivesAreHidden() = runTest {
        fixture(archive = true)
        coEvery { api.finalize(any(), any(), any(), any()) } coAnswers {
            val response = receipt(); current = owner.copy(server = "https://other.invalid"); Response.success(ApiResponse(response, null))
        }
        assertTrue(runCatching { repo().retryPending() }.isFailure)
        assertNull(journal.all().single().receipt); assertTrue(repo().protocols().isEmpty())
        current = owner.copy(account = owner.account.copy(userId = "other")); assertTrue(repo().retryPending().isEmpty())
    }
    @Test fun actualPngHashAndManifestAreCheckedNotOnlyHashShape() = runTest {
        fixture()
        coEvery { api.finalize(any(), any(), any(), any()) } throws IOException("freeze only")
        runCatching { repo().finalize("checkin", "local-original") }
        val p = journal.all().single(); val valid = receipt(p)
        valid.verifyProtocol(p)
        assertEquals(protocolSha(png), signatureDigest(signature))
        assertTrue(runCatching { valid.deepCopy().apply { addProperty("sha256", "0".repeat(64)) }.verifyProtocol(p) }.isFailure)
        assertTrue(runCatching { valid.deepCopy().apply { getAsJsonObject("session").addProperty("items_count", 99) }.verifyProtocol(p) }.isFailure)
        val changed = valid.deepCopy().apply { getAsJsonArray("events")[0].asJsonObject.addProperty("equipment_id", "wrong") }
        val manifest = changed.deepCopy().apply { remove("photos"); remove("sha256"); remove("manifest_json") }
        changed.addProperty("manifest_json", manifest.toString()); changed.addProperty("sha256", protocolSha(manifest.toString().toByteArray()))
        assertTrue(runCatching { changed.verifyProtocol(p) }.isFailure)
    }
    @Test fun unsignedRequestOmitsSignatureAndDoesNotAlterPhotoAssociation() {
        val json = gson.toJsonTree(FinalizeBookingRequest("checkin", "project", listOf("server-event"))).asJsonObject
        assertEquals(setOf("session_type", "project_id", "event_ids"), json.keySet())
        assertTrue(runCatching { signatureDigest(Base64.getEncoder().encodeToString("not PNG".toByteArray())) }.isFailure)
    }
}
