package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.JsonParser
import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import okhttp3.RequestBody
import okio.Buffer
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException

class ReturnPhotoRepositoryTest {
    private val scope = RfidOwner("https://warehouse.invalid", QueueOwner("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"))
    private var current = scope
    private val dao = BookingQueueTest.MemoryQueue()
    private val event = BulkScanEvent("33333333-3333-4333-8333-333333333333", "device", "BAR", "checkin", "2026-09-28T12:00:00Z",
        equipment_id = "44444444-4444-4444-8444-444444444444", project_id = "55555555-5555-4555-8555-555555555555",
        condition_rating = 2, condition_notes = "Scratch", quantity = 3, disposition = "damaged", server_url = scope.server)
    private val content = PhotoBytes(byteArrayOf(1, 2, 3), "image/jpeg", 10, 20)
    private val gson = Gson()
    private val saved = mutableMapOf<String, String>()
    private val journal = mockk<ReturnPhotoJournal>().also {
        every { it.all() } answers { saved.values.map { gson.fromJson(it, ReturnPhotoUpload::class.java) } }
        every { it.save(any()) } answers { val photo = firstArg<ReturnPhotoUpload>(); saved[photo.id] = gson.toJson(photo) }
    }
    private val workspaces = mockk<BookingWorkspaceJournal>()
    private val recovery = mockk<BookingRecovery>().also { coEvery { it.owner() } answers { current } }
    private val files = mockk<ReturnPhotoFiles>().also { every { it.read(any()) } returns content }
    private val api = mockk<ReturnPhotoApi>()
    private fun repo() = ReturnPhotoRepository(workspaces, journal, files, dao, recovery, api)
    private suspend fun fixture(count: Int = 1, ack: Boolean = true, archived: Boolean = false) {
        dao.stageBookings(listOf(event), scope.account)
        if (ack) dao.acknowledge(listOf(event.event_id), scope.account.tenantId, scope.account.userId)
        val uris = (1..count).joinToString(",") { "\"file:///private/photo$it.jpg\"" }
        val state = JsonParser.parseString("""{"selectedProject":{"id":"${event.project_id}"},"scannedItems":[{"equipment":{"id":"${event.equipment_id}"},"photos":[$uris]}]}""").asJsonObject
        val workspace = BookingWorkspace(scope, "checkin", "session", state, listOf(event.event_id), listOf(event), confirmed = ack, finished = archived)
        every { workspaces.read("checkin") } returns if (archived) null else workspace
        every { workspaces.read("checkout") } returns null
        every { workspaces.archives() } returns if (archived) listOf(workspace) else emptyList()
    }
    private fun receipt(id: String): ReturnPhotoReceipt {
        val p = journal.all().single { it.id == id }
        return ReturnPhotoReceipt(id, persistedScanEventId(scope.account.tenantId, event.event_id), scope.account.tenantId,
            event.equipment_id!!, event.project_id, null, scope.account.userId, p.hash!!, p.contentType!!, p.size!!, p.width!!, p.height!!,
            "2026-09-28T12:01:00Z", event.timestamp, event.condition_rating, event.condition_notes!!, event.disposition, event.quantity, null)
    }
    private fun RequestBody.bytes(): ByteArray = Buffer().also { writeTo(it) }.readByteArray()

    @Test fun serverEventIdMatchesIndependentUuidV5OidFixture() {
        assertEquals("25361eda-1d05-58dc-ad76-0f93f0091528", persistedScanEventId(scope.account.tenantId, event.event_id))
    }
    @Test fun localSizeTypeAndPixelLimitsFailClosed() {
        listOf(content.copy(contentType = "text/plain"), content.copy(width = 4097), content.copy(width = 4096, height = 4096),
            content.copy(bytes = ByteArray(3 * 1024 * 1024 + 1)), content.copy(height = 0)).forEach {
            assertTrue(runCatching { it.validate() }.isFailure)
        }
    }

    @Test fun persistsIdAndHashBeforeFirstSendAndRestartReusesExactBytes() = runTest {
        fixture()
        val attempts = mutableListOf<Pair<String, ByteArray>>()
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            val id = arg<String>(1); val bytes = arg<RequestBody>(2).bytes()
            assertEquals(content.hash, journal.all().single().hash)
            assertNotEquals(event.event_id, arg<String>(0))
            attempts += id to bytes
            throw IOException("accepted, response lost")
        }
        repo().uploadPending()
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            attempts += arg<String>(1) to arg<RequestBody>(2).bytes()
            Response.success(ApiResponse(receipt(arg(1)), null))
        }
        assertNotNull(repo().uploadPending().single().receipt)
        assertEquals(attempts[0].first, attempts[1].first)
        assertArrayEquals(attempts[0].second, attempts[1].second)
        repo().uploadPending()
        coVerify(exactly = 2) { api.upload(any(), any(), any(), scope.account, RfidServer(scope.server)) }
    }
    @Test fun partialUploadRetriesOnlyUnconfirmedPhotoAcrossArchiveRestart() = runTest {
        fixture(2, archived = true)
        val seen = mutableListOf<String>()
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            val id = arg<String>(1); seen += id
            if (seen.size == 2) throw IOException("offline")
            Response.success(ApiResponse(receipt(id), null))
        }
        val first = repo().uploadPending()
        assertEquals(1, first.count { it.receipt != null })
        val second = repo().uploadPending()
        assertEquals(2, second.count { it.receipt != null })
        assertEquals(listOf(first[0].id, first[1].id, first[1].id), seen)
    }
    @Test fun oldArchiveWithoutPhotoFieldsImportsAndMissingFileIsIndividualError() = runTest {
        fixture(2, archived = true)
        every { files.read("file:///private/photo1.jpg") } throws IOException("Lokale Fotodatei fehlt")
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(arg(1)), null)) }
        val results = repo().uploadPending()
        assertEquals(1, results.count { it.receipt != null })
        assertTrue(results.single { it.receipt == null }.error!!.contains("fehlt"))
        assertTrue(dao.getByEventId(event.event_id, scope.account.tenantId, scope.account.userId)!!.acknowledged)
    }
    @Test fun unacknowledgedBookingNeverUploadsOrCreatesAnotherStockCommand() = runTest {
        fixture(ack = false)
        assertTrue(repo().uploadPending().single().error!!.contains("bestätigte"))
        coVerify(exactly = 0) { api.upload(any(), any(), any(), any(), any()) }
        assertEquals(1, dao.getPending(scope.account.tenantId, scope.account.userId).size)
    }
    @Test fun modifiedBytesAndMalformedProofRemainPending() = runTest {
        fixture()
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            Response.success(ApiResponse(receipt(arg(1)).copy(event_id = event.event_id), null))
        }
        assertNull(repo().uploadPending().single().receipt)
        every { files.read(any()) } returns content.copy(bytes = byteArrayOf(9))
        assertTrue(repo().uploadPending().single().error!!.contains("verändert"))
        coVerify(exactly = 1) { api.upload(any(), any(), any(), any(), any()) }
    }
    @Test fun accountOrServerSwitchNeverConfirmsLateResponseOrUploadsForeignArchive() = runTest {
        fixture(archived = true)
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            val response = receipt(arg(1)); current = scope.copy(server = "https://other.invalid")
            Response.success(ApiResponse(response, null))
        }
        assertTrue(runCatching { repo().uploadPending() }.isFailure)
        assertNull(journal.all().single().receipt)
        assertTrue(repo().photos().isEmpty())
        current = scope.copy(account = scope.account.copy(userId = "other"))
        assertTrue(repo().uploadPending().isEmpty())
        coVerify(exactly = 1) { api.upload(any(), any(), any(), any(), any()) }
    }
    @Test fun picturesOfAnIssueBelongToTheIssuedBooking() = runTest {
        val issued = event.copy(event_id = "66666666-6666-4666-8666-666666666666", action = "checkout", condition_rating = null, condition_notes = null, disposition = "")
        dao.stageBookings(listOf(issued), scope.account); dao.acknowledge(listOf(issued.event_id), scope.account.tenantId, scope.account.userId)
        val state = JsonParser.parseString("""{"selectedProject":{"id":"${event.project_id}","name":"Stadtfest"},"scannedItems":[{"id":"${event.equipment_id}","name":"Lampe"},{"id":"other","name":"Ohne Foto"}],
            "photos":{"${event.equipment_id}":["file:///private/photo1.jpg"]}}""").asJsonObject
        every { workspaces.read("checkin") } returns null
        every { workspaces.read("checkout") } returns BookingWorkspace(scope, "checkout", "session", state, listOf(issued.event_id), listOf(issued), confirmed = true)
        every { workspaces.archives() } returns emptyList()
        coEvery { api.upload(any(), any(), any(), any(), any()) } coAnswers {
            assertEquals(persistedScanEventId(scope.account.tenantId, issued.event_id), arg<String>(0))
            Response.success(ApiResponse(receipt(arg(1)).copy(event_id = arg(0), condition_rating = null, condition_notes = "", disposition = ""), null))
        }
        val photo = repo().uploadPending().single()
        assertNull(photo.error); assertNotNull(photo.receipt)
        assertEquals("Lampe" to "Stadtfest", photo.equipmentName to photo.projectName)
    }
    @Test fun anIssueWithoutPicturesFromAnOlderVersionIsFine() {
        val state = JsonParser.parseString("""{"scannedItems":[{"id":"eq"}]}""").asJsonObject
        assertTrue(BookingWorkspace(scope, "checkout", "session", state).photographed().isEmpty())
    }
    @Test fun receiptAdapterRejectsMissingRequiredNullKeysAndWrongHash() = runTest {
        fixture(); repo().photos()
        val p = journal.all().single().copy(hash = content.hash, size = 3, contentType = "image/jpeg", width = 10, height = 20)
        journal.save(p)
        val valid = receipt(p.id)
        assertEquals(valid, gson.fromJson(gson.toJson(valid), ReturnPhotoReceipt::class.java))
        val json = gson.toJsonTree(valid).asJsonObject.apply { remove("session_id") }
        assertTrue(runCatching { gson.fromJson(json, ReturnPhotoReceipt::class.java) }.isFailure)
        assertTrue(runCatching { valid.copy(sha256 = "wrong").verify(p) }.isFailure)
    }
}
