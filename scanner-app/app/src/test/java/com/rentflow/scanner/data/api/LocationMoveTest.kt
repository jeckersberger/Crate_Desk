package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.MediaType.Companion.toMediaType
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class LocationMoveTest {
    private val api = mockk<LocationStockApi>()
    private val tokens = mockk<TokenManager>()
    private val settings = mockk<SettingsDataStore>()
    private val journal = mockk<LocationMoveJournal>()
    private val gson = GsonBuilder().serializeNulls().create()
    private val account = QueueOwner(UUID.randomUUID().toString(), UUID.randomUUID().toString())
    private val owner = RfidOwner("http://fixture.invalid", account)
    private val equipment = UUID.randomUUID().toString()
    private val location = UUID.randomUUID().toString()
    private val stock = LocationStock(equipment, 4, 10, 7, 2, 1, 0, 7, 2, emptyList(), true, false, "good", "available", JsonArray())
    private val slot = StockLocation(location, account.tenantId, "A-01", null, true)
    private val selection = LocationSelection(owner, stock, listOf(slot))
    private var durable: String? = null
    private val repo: LocationStockRepository
    init {
        every { tokens.currentOwner() } returns account
        every { settings.serverUrl } returns flowOf(owner.server)
        every { journal.read() } answers { durable?.let { gson.fromJson(it, PendingLocationMove::class.java) } }
        every { journal.save(any()) } answers { durable = gson.toJson(firstArg<PendingLocationMove>()) }
        every { journal.clear() } answers { durable = null }
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(stock, null))
        repo = LocationStockRepository(api, tokens, settings, journal)
    }
    private fun receipt(command: LocationCommand, before: LocationStock = stock) = LocationReceipt(command.operation_id, "move_stock", equipment,
        account.userId, "2026-09-28T12:00:00Z", command.reason, command.stock_class, command.quantity,
        command.from_location_id, command.to_location_id, before, before.copy(stock_revision = 5,
            unassigned_available = 5, locations = listOf(LocationBalance(location, 2, 0))))
    private fun accept(command: LocationCommand): Response<ApiResponse<LocationReceipt>> {
        val receipt = receipt(command)
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(receipt.after, null))
        return Response.success(ApiResponse(receipt, null))
    }
    @Test fun persistsBeforeHttpAndReplaysSameCommandAfterProcessDeath() = runTest {
        var first: LocationCommand? = null
        coEvery { api.move(any(), any(), any(), any()) } coAnswers {
            first = secondArg()
            assertEquals(first, journal.read()!!.command)
            assertEquals(true, journal.read()!!.attempted)
            throw IOException("lost response")
        }
        assertTrue(runCatching { repo.confirm(selection, null, location, "available", 2, " shelf move ") }.isFailure)
        coEvery { api.move(any(), any(), any(), any()) } coAnswers { assertEquals(first, secondArg()); accept(secondArg()) }
        val restarted = LocationStockRepository(api, tokens, settings, journal)
        assertEquals(5, restarted.retry().current.stock_revision)
        assertNull(durable)
    }
    @Test fun acceptedReceiptSurvivesRefreshFailureWithoutSecondPost() = runTest {
        coEvery { api.move(any(), any(), any(), any()) } coAnswers {
            val receipt = receipt(secondArg())
            coEvery { api.stock(equipment, account, any()) } throws IOException("refresh failed")
            Response.success(ApiResponse(receipt, null))
        }
        assertTrue(runCatching { repo.confirm(selection, null, location, "available", 2, "move") }.isFailure)
        val accepted = journal.read()!!.receipt!!
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(accepted.after, null))
        assertEquals(accepted, repo.retry().receipt)
        coVerify(exactly = 1) { api.move(any(), any(), any(), any()) }
    }
    @Test fun serverAndAccountSwitchCannotReplay() = runTest {
        coEvery { api.move(any(), any(), any(), any()) } throws IOException("unknown")
        runCatching { repo.confirm(selection, null, location, "available", 2, "move") }
        every { settings.serverUrl } returns flowOf("http://other.invalid")
        assertTrue(runCatching { repo.retry() }.isFailure)
        every { settings.serverUrl } returns flowOf(owner.server)
        every { tokens.currentOwner() } returns QueueOwner(account.tenantId, UUID.randomUUID().toString())
        assertTrue(runCatching { repo.retry() }.isFailure)
        coVerify(exactly = 1) { api.move(any(), any(), any(), any()) }
    }
    @Test fun malformedSuccessRemainsDurableAndUnconfirmed() = runTest {
        coEvery { api.move(any(), any(), any(), any()) } coAnswers {
            val receipt = receipt(secondArg()).copy(quantity = 999)
            Response.success(ApiResponse(receipt, null))
        }
        assertTrue(runCatching { repo.confirm(selection, null, location, "available", 2, "move") }.isFailure)
        assertNotNull(journal.read())
        assertNull(journal.read()!!.receipt)
    }
    @Test fun rejectedInitialCommandRequiresExplicitDismissal() = runTest {
        coEvery { api.move(any(), any(), any(), any()) } returns Response.error(409, "conflict".toResponseBody())
        runCatching { repo.confirm(selection, null, location, "available", 2, "move") }
        assertTrue(journal.read()!!.rejected)
        assertTrue(runCatching { repo.retry() }.isFailure)
        repo.dismissRejected()
        assertNull(durable)
    }
    @Test fun uncertainReplayRejectionCannotDiscardPotentialAcceptance() = runTest {
        coEvery { api.move(any(), any(), any(), any()) } throws IOException("uncertain")
        runCatching { repo.confirm(selection, null, location, "available", 2, "move") }
        coEvery { api.move(any(), any(), any(), any()) } returns Response.error(409, "conflict".toResponseBody())
        runCatching { repo.retry() }
        assertFalse(journal.read()!!.rejected)
        assertTrue(runCatching { repo.dismissRejected() }.isFailure)
    }
    @Test fun stalePhysicalSnapshotCannotStartMove() = runTest {
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(stock.copy(stock_revision = 5), null))
        assertTrue(runCatching { repo.confirm(selection, null, location, "available", 2, "move") }.isFailure)
        assertNull(durable)
        coVerify(exactly = 0) { api.move(any(), any(), any(), any()) }
    }
    @Test fun changedDerivedReservationsDoNotInvalidatePhysicalReceipt() = runTest {
        val changed = stock.copy(prepared_remaining = 2, conflicts = JsonArray().apply { add(JsonObject().apply { addProperty("code", "reservation") }) })
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(changed, null))
        coEvery { api.move(any(), any(), any(), any()) } coAnswers {
            val result = receipt(secondArg(), changed)
            coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(result.after, null))
            Response.success(ApiResponse(result, null))
        }
        assertEquals(5, repo.confirm(selection, null, location, "available", 2, "move").current.stock_revision)
    }
    @Test fun strictJsonRejectsMissingNullSelectorsAndMissingStockFields() {
        val command = LocationCommand(UUID.randomUUID().toString(), expected_revision = 4, from_location_id = null, to_location_id = location, stock_class = "available", quantity = 2, reason = "move")
        val wire = gson.toJsonTree(command).asJsonObject
        assertTrue(wire.has("from_location_id") && wire["from_location_id"].isJsonNull)
        val valid = gson.toJsonTree(receipt(command)).asJsonObject
        valid.remove("from_location_id")
        assertTrue(runCatching { gson.fromJson(valid, LocationReceipt::class.java) }.isFailure)
        val badStock = gson.toJsonTree(stock).asJsonObject
        badStock.remove("unassigned_available")
        assertTrue(runCatching { gson.fromJson(badStock, LocationStock::class.java) }.isFailure)
        assertNull(gson.fromJson("{\"page\":1,\"per_page\":100}", PageMeta::class.java).total)
        val catalog = gson.toJsonTree(slot).asJsonObject
        catalog.remove("is_active")
        assertTrue(runCatching { gson.fromJson(catalog, StockLocation::class.java) }.isFailure)
    }
    @Test fun exactDeltaRejectsDifferentBucketOrStockClass() {
        val command = LocationCommand(UUID.randomUUID().toString(), expected_revision = 4, from_location_id = null, to_location_id = location, stock_class = "available", quantity = 2, reason = "move")
        val valid = receipt(command)
        valid.validate(command, stock, account)
        val bad = valid.copy(after = valid.after.copy(locations = listOf(LocationBalance(location, 1, 1))))
        assertTrue(runCatching { bad.validate(command, stock, account) }.isFailure)
    }
    @Test fun catalogPaginatesAndRejectsForeignTenant() = runTest {
        val second = slot.copy(id = UUID.randomUUID().toString(), code = "B-01")
        coEvery { api.locations(1, any(), account, any()) } returns Response.success(ApiResponse(listOf(slot), null, meta = PageMeta(1,1,2)))
        coEvery { api.locations(2, any(), account, any()) } returns Response.success(ApiResponse(listOf(second), null, meta = PageMeta(2,1,2)))
        assertEquals(listOf(slot, second), repo.catalog())
        coEvery { api.locations(2, any(), account, any()) } returns Response.success(ApiResponse(listOf(second.copy(tenant_id = UUID.randomUUID().toString())), null, meta = PageMeta(2,1,2)))
        assertTrue(runCatching { repo.catalog() }.isFailure)
    }
    @Test fun realEmptyCatalogWireOmitsTotalButNonemptyMissingTotalRemainsInvalid() = runTest {
        val type = object : com.google.gson.reflect.TypeToken<ApiResponse<List<StockLocation>>>() {}.type
        val empty = gson.fromJson<ApiResponse<List<StockLocation>>>("{\"data\":[],\"meta\":{\"page\":1,\"per_page\":100}}", type)
        coEvery { api.locations(1, any(), account, any()) } returns Response.success(empty)
        assertTrue(repo.catalog().isEmpty())
        coEvery { api.locations(1, any(), account, any()) } returns Response.success(empty.copy(data = listOf(slot)))
        assertTrue(runCatching { repo.catalog() }.isFailure)
        coEvery { api.locations(1, any(), account, any()) } returns Response.success(empty.copy(meta = PageMeta(1, 50, null)))
        assertTrue(runCatching { repo.catalog() }.isFailure)
    }
    @Test fun inactiveDestinationAndInsufficientSourceNeverSend() = runTest {
        assertTrue(runCatching { repo.confirm(selection.copy(locations = listOf(slot.copy(is_active = false))), null, location, "available", 2, "move") }.isFailure)
        assertTrue(runCatching { repo.confirm(selection, null, location, "available", 8, "move") }.isFailure)
        assertNull(durable)
        coVerify(exactly = 0) { api.move(any(), any(), any(), any()) }
    }
    @Test fun inactiveEquipmentCanBeMovedWithoutReactivation() = runTest {
        val inactive = stock.copy(is_active = false)
        coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(inactive, null))
        coEvery { api.move(any(), any(), any(), any()) } coAnswers {
            val result = receipt(secondArg(), inactive)
            coEvery { api.stock(equipment, account, any()) } returns Response.success(ApiResponse(result.after, null))
            Response.success(ApiResponse(result, null))
        }
        val moved = repo.confirm(selection.copy(stock = inactive), null, location, "available", 2, "physical move")
        assertFalse(moved.current.is_active)
        assertEquals(2L, moved.current.quantity(location, "available"))
        assertNull(durable)
        coVerify(exactly = 1) { api.move(any(), any(), any(), any()) }
    }
    @Test fun unresolvedReconciliationStillBlocksInactiveEquipmentMoves() = runTest {
        val unresolved = stock.copy(is_active = false, reconciliation_required = true)
        assertTrue(runCatching { repo.confirm(selection.copy(stock = unresolved), null, location, "available", 2, "physical move") }.isFailure)
        assertNull(durable)
        coVerify(exactly = 0) { api.move(any(), any(), any(), any()) }
    }
    @Test fun retrofitMoveWirePreservesExplicitNullSelectorsAndScopeTags() = runTest {
        val command = LocationCommand(UUID.randomUUID().toString(), expected_revision = 4, from_location_id = null,
            to_location_id = location, stock_class = "available", quantity = 2, reason = "move")
        val http = okhttp3.OkHttpClient.Builder().addInterceptor { chain ->
            val request = chain.request()
            assertEquals("/api/v1/equipment/$equipment/location-commands", request.url.encodedPath)
            assertEquals(account, request.tag(QueueOwner::class.java))
            assertEquals(RfidServer(owner.server), request.tag(RfidServer::class.java))
            val buffer = okio.Buffer(); request.body!!.writeTo(buffer)
            val wire = JsonParser.parseString(buffer.readUtf8()).asJsonObject
            assertTrue(wire.has("from_location_id") && wire["from_location_id"].isJsonNull)
            assertEquals(location, wire["to_location_id"].asString)
            okhttp3.Response.Builder().request(request).protocol(okhttp3.Protocol.HTTP_1_1).code(201).message("Created")
                .body(gson.toJson(ApiResponse(receipt(command), null)).toResponseBody("application/json".toMediaType())).build()
        }.build()
        val wireApi = retrofit2.Retrofit.Builder().baseUrl("http://fixture.invalid/").client(http)
            .addConverterFactory(retrofit2.converter.gson.GsonConverterFactory.create(gson)).build().create(LocationStockApi::class.java)
        val result = wireApi.move(equipment, command, account, RfidServer(owner.server))
        result.body()!!.data!!.validate(command, stock, account)
    }
}
