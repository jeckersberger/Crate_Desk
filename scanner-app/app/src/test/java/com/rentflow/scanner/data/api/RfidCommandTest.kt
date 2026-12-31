package com.rentflow.scanner.data.api

import com.google.gson.GsonBuilder
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import okhttp3.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class RfidCommandTest {
    private val api = mockk<RfidApi>()
    private val tokens = mockk<TokenManager>()
    private val settings = mockk<SettingsDataStore>()
    private val journal = mockk<RfidJournal>()
    private val gson = GsonBuilder().serializeNulls().create()
    private val account = QueueOwner(UUID.randomUUID().toString(), UUID.randomUUID().toString())
    private val owner = RfidOwner("http://fixture.invalid", account)
    private val snapshot = RfidSnapshot(UUID.randomUUID().toString(), 4, null)
    private val selection = RfidSelection(owner, snapshot, "Fixture")
    private var durable: String? = null
    private val repository: RfidRepository
    init {
        every { tokens.currentOwner() } returns account
        every { settings.serverUrl } returns flowOf(owner.server)
        every { journal.read() } answers { durable?.let { gson.fromJson(it, PendingRfid::class.java) } }
        every { journal.save(any()) } answers { durable = gson.toJson(firstArg<PendingRfid>()) }
        every { journal.clear() } answers { durable = null }
        coEvery { api.snapshot(snapshot.equipment_id, account, any()) } returns Response.success(ApiResponse(snapshot, null))
        repository = RfidRepository(api, tokens, settings, journal)
    }
    private fun receipt(command: RfidCommand) = RfidReceipt(command.operation_id, command.action, command.reason,
        account.userId, "2026-09-19T12:00:00Z", snapshot, snapshot.copy(rfid_revision = 5, rfid_tag = command.rfid_tag))
    private fun current(tag: String? = "AB12", revision: Long = 5) {
        coEvery { api.snapshot(snapshot.equipment_id, account, any()) } returns Response.success(ApiResponse(snapshot.copy(rfid_revision = revision, rfid_tag = tag), null))
        if (tag != null) coEvery { api.resolve(tag, "rfid", account, any()) } returns Response.success(ApiResponse(EquipmentDto(snapshot.equipment_id, rfid_tag = tag), null))
    }
    @Test fun persistsBeforeSendAndRetriesExactCommandAfterProcessDeath() = runTest {
        var sent: RfidCommand? = null
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            val command = secondArg<RfidCommand>()
            assertEquals(command, journal.read()!!.command)
            sent = command
            throw IOException("offline after send")
        }
        assertTrue(runCatching { repository.confirm(selection, " ab12 ", " reason ") }.isFailure)
        val first = sent!!
        assertEquals("AB12", first.rfid_tag)
        assertEquals("reason", first.reason)
        current()
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            assertEquals(first, secondArg<RfidCommand>())
            Response.success(ApiResponse(receipt(first), null))
        }
        val restarted = RfidRepository(api, tokens, settings, journal)
        assertTrue(restarted.retry().stillAssigned)
        assertNull(durable)
    }
    @Test fun crossAccountAndServerCannotReplayPendingOrStartStaleSelection() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } throws IOException("unknown")
        runCatching { repository.confirm(selection, "AB12", "reason") }
        every { tokens.currentOwner() } returns QueueOwner(account.tenantId, UUID.randomUUID().toString())
        assertTrue(runCatching { repository.retry() }.isFailure)
        every { tokens.currentOwner() } returns account
        every { settings.serverUrl } returns flowOf("http://other.invalid")
        assertTrue(runCatching { repository.retry() }.isFailure)
        coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
        assertNotNull(durable)
    }
    @Test fun collisionIsNotAutomaticallyRetriedAndMustBeExplicitlyDismissed() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } returns Response.error(409, """{"error":{"message":"already assigned","code":"CONFLICT"}}""".toResponseBody())
        assertTrue(runCatching { repository.confirm(selection, "AB12", "reason") }.isFailure)
        assertTrue(journal.read()!!.rejected)
        assertTrue(runCatching { repository.retry() }.isFailure)
        coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
        repository.dismissRejected()
        assertNull(durable)
    }
    @Test fun uncertainAttemptCannotBeDiscardedAfterRetryForbiddenOrConflict() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            assertEquals(true, journal.read()!!.attempted)
            throw IOException("response lost")
        }
        assertTrue(runCatching { repository.confirm(selection, "AB12", "reason") }.isFailure)
        val command = journal.read()!!.command
        val restarted = RfidRepository(api, tokens, settings, journal)
        for (status in listOf(403, 409)) {
            coEvery { api.command(any(), any(), any(), any()) } returns Response.error(status, "{}".toResponseBody())
            assertTrue(runCatching { restarted.retry() }.isFailure)
            assertFalse(journal.read()!!.rejected)
            assertTrue(runCatching { restarted.dismissRejected() }.isFailure)
            assertTrue(runCatching { restarted.confirm(selection, "CD34", "new") }.isFailure)
            assertEquals(command, journal.read()!!.command)
        }
        current()
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            assertEquals(command, secondArg<RfidCommand>())
            Response.success(ApiResponse(receipt(command), null))
        }
        assertTrue(restarted.retry().stillAssigned)
        assertNull(durable)
    }
    @Test fun malformedReceiptStaysUncertainAndOldReceiptNeverClaimsCurrentMapping() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            Response.success(ApiResponse(receipt(secondArg()).copy(actor_id = UUID.randomUUID().toString()), null))
        }
        assertTrue(runCatching { repository.confirm(selection, "AB12", "reason") }.isFailure)
        assertNotNull(durable)
        val command = journal.read()!!.command
        coEvery { api.command(any(), any(), any(), any()) } returns Response.success(ApiResponse(receipt(command), null))
        current("CD34", 6)
        assertFalse(repository.retry().stillAssigned)
        assertNull(durable)
    }
    @Test fun onlyNotFoundIsUnknownAndOfflinePreflightDoesNotCreateJournal() = runTest {
        coEvery { api.resolve(any(), any(), any(), any()) } returns Response.error(500, "{}".toResponseBody())
        assertFalse(runCatching { repository.resolve("AB12", "rfid") }.exceptionOrNull() is IdentifierNotFound)
        coEvery { api.resolve(any(), any(), any(), any()) } returns Response.error(404, "{}".toResponseBody())
        assertTrue(runCatching { repository.resolve("AB12", "rfid") }.exceptionOrNull() is IdentifierNotFound)
        coEvery { api.snapshot(any(), any(), any()) } throws IOException("offline")
        assertTrue(runCatching { repository.confirm(selection, "AB12", "reason") }.isFailure)
        assertNull(durable)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun snapshotRequiresExplicitNullAndReceiptMatchesAllCommandFields() {
        val valid = """{"equipment_id":"${snapshot.equipment_id}","rfid_revision":4,"rfid_tag":null}"""
        assertEquals(snapshot, gson.fromJson(valid, RfidSnapshot::class.java))
        assertTrue(runCatching { gson.fromJson(valid.replace(",\"rfid_tag\":null", ""), RfidSnapshot::class.java) }.isFailure)
        val command = RfidCommand(UUID.randomUUID().toString(), "bind", 4, "reason", "AB12")
        val good = receipt(command)
        good.validate(command, snapshot, account)
        listOf(good.copy(operation_id = UUID.randomUUID().toString()), good.copy(action = "unbind"),
            good.copy(reason = "other"), good.copy(after = good.after.copy(rfid_revision = 6)),
            good.copy(after = good.after.copy(rfid_tag = "CD34"))).forEach {
            assertTrue(runCatching { it.validate(command, snapshot, account) }.isFailure)
        }
    }
    @Test fun realRetrofitUsesExactCommandAndTypedResolveWire() = runTest {
        val requests = mutableListOf<Request>()
        var body = ""
        val client = OkHttpClient.Builder().addInterceptor { chain ->
            val request = chain.request(); requests += request
            request.body?.let { val buffer = okio.Buffer(); it.writeTo(buffer); body = buffer.readUtf8() }
            val json = when {
                request.url.encodedPath.endsWith("rfid-commands") -> """{"data":${gson.toJson(receipt(RfidCommand(UUID.randomUUID().toString(), "unbind", 4, "reason")))}}"""
                request.url.encodedPath.endsWith("/rfid") -> """{"data":${gson.toJson(snapshot)}}"""
                else -> """{"data":{"id":"${snapshot.equipment_id}","rfid_tag":"AB12"}}"""
            }
            okhttp3.Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(200).message("OK").body(json.toResponseBody("application/json".toMediaType())).build()
        }.build()
        val wire = Retrofit.Builder().baseUrl("http://fixture.invalid/").client(client).addConverterFactory(GsonConverterFactory.create()).build().create(RfidApi::class.java)
        wire.command(snapshot.equipment_id, RfidCommand(UUID.randomUUID().toString(), "unbind", 4, "reason"), account, RfidServer(owner.server))
        assertEquals("POST", requests.last().method)
        assertEquals("/api/v1/equipment/${snapshot.equipment_id}/rfid-commands", requests.last().url.encodedPath)
        assertFalse(body.contains("rfid_tag"))
        wire.snapshot(snapshot.equipment_id, account, RfidServer(owner.server))
        wire.resolve("AB12", "rfid", account, RfidServer(owner.server))
        assertEquals("/api/v1/scan/resolve/AB12", requests.last().url.encodedPath)
        assertEquals("rfid", requests.last().url.queryParameter("kind"))
        assertEquals(account, requests.last().tag(QueueOwner::class.java))
    }
    @Test fun untaggedDevicesAreCollectedAcrossServerPagesWithoutWriting() = runTest {
        fun page(untagged: Int, size: Int = 100) = Response.success(ApiResponse(List(size) {
            EquipmentDto(UUID.randomUUID().toString(), rfid_tag = if (it < untagged) "" else "AB12") }, null))
        coEvery { api.equipment(1, 100, account, any()) } returns page(5)
        coEvery { api.equipment(2, 100, account, any()) } returns page(17)
        coEvery { api.equipment(3, 100, account, any()) } returns Response.success(ApiResponse(listOf(
            EquipmentDto("a"), EquipmentDto("retired", status = "retired"), EquipmentDto("inactive", is_active = false)), null))
        val first = repository.untagged("")
        assertEquals(22, first.items.size); assertEquals(3, first.next)
        val rest = repository.untagged("", first.next!!)
        assertEquals(listOf("a"), rest.items.map { it.id }); assertNull(rest.next)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
}
