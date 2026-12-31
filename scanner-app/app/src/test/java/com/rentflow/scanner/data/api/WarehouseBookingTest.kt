package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.security.MessageDigest
import java.util.UUID

class WarehouseBookingTest {
    private val gson = GsonBuilder().serializeNulls().create()
    private val api = mockk<WarehouseBookingApi>()
    private val rfid = mockk<RfidApi>()
    private val stocks = mockk<LocationStockRepository>()
    private val journal = mockk<WarehouseBookingJournal>()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val eq = EquipmentDto(id(), "ART-01", "Scheinwerfer", rfid_tag = "AABB")
    private val loc = StockLocation(id(), owner.account.tenantId, "A-01", "LOC-01", true)
    private val stock = LocationStock(eq.id, 7, 10, 5, 2, 1, 6, 5, 2, emptyList(), true, false, "good", "available", JsonArray(), 2)
    private val selected = LocationSelection(owner, stock, listOf(loc))
    private val durable = mutableMapOf<String, String>()
    private val repo = WarehouseBookingRepository(api, rfid, stocks, journal)
    init {
        coEvery { stocks.owner() } returns owner
        coEvery { stocks.select(eq.id) } returns selected
        every { journal.all(any()) } answers { durable.values.map { gson.fromJson(it, WarehouseDraft::class.java) }.filter { it.owner == firstArg<RfidOwner>() } }
        every { journal.save(any()) } answers { val draft = firstArg<WarehouseDraft>(); durable[draft.id] = gson.toJson(draft) }
    }
    private fun id() = UUID.randomUUID().toString()
    private fun seal(receipt: WarehouseReceipt): WarehouseReceipt {
        val manifest = gson.toJsonTree(receipt).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        val hash = MessageDigest.getInstance("SHA-256").digest(manifest.toByteArray()).joinToString("") { "%02x".format(it) }
        return receipt.copy(sha256 = hash, manifest_json = manifest)
    }
    private fun receipt(command: WarehouseCommand, before: LocationStock = stock) = seal(WarehouseReceipt(command.operation_id,
        owner.account.tenantId, eq.id, owner.account.userId, command.action, "2026-09-28T12:00:00Z", command.location_id,
        command.quantity, command.condition, command.stockClass(), command.reason, command.reference, before, warehousePreview(before, command), "", ""))
    private suspend fun draft(action: String = "receive_stock", location: String? = null): WarehouseDraft {
        val draft = repo.select(eq, owner)
        return repo.edit(draft.id, action = action, location = location, changeLocation = true, quantity = "2", reason = "Lieferschein geprüft", reference = "LS-42")
    }
    @Test fun exactWireRequiresNullLocationAndEmptyReferenceForBothActions() {
        for (action in listOf("receive_stock", "block_stock")) {
            val command = WarehouseCommand(id(), action, 7, null, 2, "damaged", "Grund", "")
            val json = gson.toJsonTree(command).asJsonObject
            assertEquals(setOf("operation_id", "action", "expected_revision", "location_id", "quantity", "condition", "reason", "reference"), json.keySet())
            assertTrue(json["location_id"].isJsonNull); assertEquals("", json["reference"].asString)
            assertEquals(command, gson.fromJson(json, WarehouseCommand::class.java))
        }
    }
    @Test fun multipleOfflineDraftsSurviveRestartAndSelectingAgainDoesNotResetQuantities() = runTest {
        val first = draft(location = loc.id)
        val other = eq.copy(id = id(), name = "Kabel")
        coEvery { stocks.select(other.id) } returns selected.copy(stock = stock.copy(equipment_id = other.id))
        val second = repo.select(other, owner); repo.edit(second.id, quantity = "9", reason = "Zweiter Artikel")
        coEvery { stocks.select(any()) } throws IOException("offline")
        val restarted = WarehouseBookingRepository(api, rfid, stocks, journal)
        assertEquals(2, restarted.drafts().size)
        assertEquals(first, restarted.select(eq, owner)); assertEquals("9", restarted.drafts().single { it.id == second.id }.quantity)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun frozenPayloadIsDurableBeforeWireAndLostReplyRetriesExactlyAfterRestart() = runTest {
        val draft = draft(); val frozen = repo.freeze(draft.id); val command = frozen.command!!
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            assertEquals(command, journal.all(owner).single().command); throw IOException("lost")
        }
        assertTrue(runCatching { repo.submit(draft.id) }.isFailure)
        assertTrue(runCatching { repo.edit(draft.id, quantity = "99") }.isFailure)
        val proof = receipt(command)
        coEvery { api.command(eq.id, command, owner.account, RfidServer(owner.server)) } returns Response.success(ApiResponse(proof, null))
        val restarted = WarehouseBookingRepository(api, rfid, stocks, journal)
        assertEquals(proof, restarted.submit(draft.id).receipt); restarted.submit(draft.id)
        coVerify(exactly = 2) { api.command(eq.id, command, owner.account, RfidServer(owner.server)) }
        coEvery { stocks.select(any()) } throws IOException("refresh failed")
        assertTrue(runCatching { restarted.fresh(draft.id) }.isFailure)
        assertEquals(proof, restarted.drafts().single().receipt)
    }
    @Test fun failedPersistencePreventsAnyNetworkSend() = runTest {
        val draft = draft()
        every { journal.save(match { it.command != null }) } throws IllegalStateException("disk full")
        assertTrue(runCatching { repo.freeze(draft.id) }.isFailure)
        assertTrue(runCatching { repo.submit(draft.id) }.isFailure)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun cancellationFenceSurvivesLostReplyAndOnlyThenAllowsFreshDraft() = runTest {
        val draft = draft(); val command = repo.freeze(draft.id).command!!
        coEvery { api.resolve(any(), any(), any(), any(), any()) } coAnswers {
            assertTrue(journal.all(owner).single().resolving); throw IOException("lost fence")
        }
        assertTrue(runCatching { repo.resolve(draft.id) }.isFailure)
        val restarted = WarehouseBookingRepository(api, rfid, stocks, journal)
        assertTrue(runCatching { restarted.submit(draft.id) }.isFailure)
        assertTrue(runCatching { restarted.fresh(draft.id) }.isFailure)
        val proof = WarehouseResolution(command.operation_id, owner.account.tenantId, eq.id, owner.account.userId, command.action,
            "cancelled", "2026-09-28T12:00:00Z", gson.toJsonTree(command).asJsonObject, null)
        coEvery { api.resolve(eq.id, command.operation_id, WarehouseResolve(command), owner.account, any()) } returns Response.success(ApiResponse(proof, null))
        restarted.resolve(draft.id); val fresh = restarted.fresh(draft.id)
        assertNotEquals(draft.id, fresh.id); assertEquals(2, restarted.drafts().size)
        assertTrue(runCatching { restarted.submit(draft.id) }.isFailure)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun acceptedResolutionAndMalformedEchoNeverBecomeAnotherStockCommand() = runTest {
        val draft = draft(); val command = repo.freeze(draft.id).command!!
        val proof = WarehouseResolution(command.operation_id, owner.account.tenantId, eq.id, owner.account.userId, command.action,
            "accepted", "2026-09-28T12:00:00Z", gson.toJsonTree(command).asJsonObject, receipt(command))
        coEvery { api.resolve(any(), any(), any(), any(), any()) } returns Response.success(ApiResponse(proof.copy(command = JsonObject()), null))
        assertTrue(runCatching { repo.resolve(draft.id) }.isFailure); assertNull(journal.all(owner).single().receipt)
        coEvery { api.resolve(any(), any(), any(), any(), any()) } returns Response.success(ApiResponse(proof, null))
        assertEquals(proof.receipt, repo.resolve(draft.id).receipt)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun ownerSwitchCannotAcceptLateReceiptOrReadForeignDraft() = runTest {
        val draft = draft(); val command = repo.freeze(draft.id).command!!
        val other = owner.copy(server = "https://other.invalid")
        coEvery { api.command(any(), any(), any(), any()) } coAnswers {
            coEvery { stocks.owner() } returns other
            Response.success(ApiResponse(receipt(command), null))
        }
        assertTrue(runCatching { repo.submit(draft.id) }.isFailure)
        assertTrue(repo.drafts().isEmpty()); assertTrue(runCatching { repo.submit(draft.id) }.isFailure)
        coEvery { stocks.owner() } returns owner
        assertEquals(command, repo.drafts().single().command); assertNull(repo.drafts().single().receipt)
    }
    @Test fun receiptMustMatchHashExactDeltaScopeAndNullableRequiredFields() = runTest {
        val draft = draft(); val command = repo.freeze(draft.id).command!!; val good = receipt(command)
        good.validate(owner.account, eq.id, command, stock)
        for (bad in listOf(good.copy(sha256 = "0".repeat(64)), seal(good.copy(actor_id = id())),
            seal(good.copy(after = good.after.copy(quantity_in_transit = 0))), seal(good.copy(after = good.after.copy(prepared_remaining = 0))))) {
            coEvery { api.command(any(), any(), any(), any()) } returns Response.success(ApiResponse(bad, null))
            assertTrue(runCatching { repo.submit(draft.id) }.isFailure); assertNull(journal.all(owner).single().receipt)
        }
        val raw = gson.toJsonTree(good).asJsonObject.apply { remove("location_id") }
        assertTrue(runCatching { gson.fromJson(raw, WarehouseReceipt::class.java) }.isFailure)
    }
    @Test fun damageMovesOnlyAvailableQuantityAndPreservesPreparedRentalAndTransit() = runTest {
        val draft = draft("block_stock"); val command = repo.freeze(draft.id).command!!; val proof = receipt(command)
        proof.validate(owner.account, eq.id, command, stock)
        assertEquals(10L, proof.after.quantity_total); assertEquals(3L, proof.after.quantity_available); assertEquals(4L, proof.after.quantity_blocked)
        assertEquals(stock.condition, proof.after.condition); assertEquals(6L, proof.after.prepared_remaining)
        assertEquals(1L, proof.after.quantity_outstanding); assertEquals(2L, proof.after.quantity_in_transit)
    }
    @Test fun invalidQuantityUnknownLocationInactiveDestinationAndReadFailureDoNotCreateCommands() = runTest {
        val draft = draft()
        for (quantity in listOf("", "0", "-1", "1.5", "2147483648")) {
            repo.edit(draft.id, quantity = quantity); assertTrue(runCatching { repo.freeze(draft.id) }.isFailure)
        }
        assertTrue(runCatching { repo.edit(draft.id, location = id(), changeLocation = true) }.isFailure)
        val inactive = draft.copy(id = id(), selection = selected.copy(locations = listOf(loc.copy(is_active = false))), location = loc.id, quantity = "2")
        journal.save(inactive); assertTrue(runCatching { repo.freeze(inactive.id) }.isFailure)
        coEvery { stocks.select(any()) } throws IOException("unavailable")
        assertTrue(runCatching { repo.select(eq.copy(id = id()), owner) }.isFailure)
        assertTrue(journal.all(owner).all { it.command == null })
    }
    @Test fun searchHonorsPaginationAndTenantAndAcceptsDocumentedEmptyPage() = runTest {
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(null, PageMeta(1, 50, null)))
        assertTrue(repo.search("missing", 1, owner).items.isEmpty())
        val rows = listOf(CountArticleDto(eq.id, owner.account.tenantId, eq.name, eq.barcode))
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(rows, PageMeta(1, 50, 1)))
        assertEquals(eq.id, repo.search("article", 1, owner).items.single().id)
        assertTrue(runCatching { repo.search("article", 2, owner) }.isFailure)
        coEvery { rfid.countEquipment(any(), any(), any(), any(), any()) } returns Response.success(CountCatalogResponse(rows.map { it.copy(tenant_id = id()) }, PageMeta(1, 50, 1)))
        assertTrue(runCatching { repo.search("article", 1, owner) }.isFailure)
    }
    @Test fun actualGoWarehouseWireReceiptAndResolverValidateWithoutReencodingManifest() {
        val path = System.getenv("WAREHOUSE_WIRE_FIXTURE")
        org.junit.Assume.assumeTrue("Actual Go warehouse fixture", !path.isNullOrBlank())
        val raw = JsonParser.parseString(java.io.File(path!!).readText().removePrefix("\uFEFF")).asJsonObject
        for ((commandKey, receiptKey) in listOf("command" to "receipt", "damage_command" to "damage_receipt")) {
            val command = gson.fromJson(raw[commandKey], WarehouseCommand::class.java)
            val receipt = gson.fromJson(raw[receiptKey], WarehouseReceipt::class.java)
            receipt.validate(QueueOwner(receipt.tenant_id, receipt.actor_id), receipt.equipment_id, command, receipt.before)
        }
        val resolution = gson.fromJson(raw["resolution"], WarehouseResolution::class.java)
        val receipt = resolution.receipt!!
        resolution.validate(gson.fromJson(resolution.command, WarehouseCommand::class.java), receipt.before, QueueOwner(receipt.tenant_id, receipt.actor_id))
    }
    @Test fun onlineReassignmentOverridesCacheAndOnlyOutagePermitsLabeledUnambiguousFallback() = runTest {
        draft()
        val reassigned = eq.copy(id = id(), name = "Neu zugeordnet")
        coEvery { rfid.resolve("AABB", "rfid", owner.account, any()) } returns Response.success(ApiResponse(reassigned, null))
        assertEquals(WarehouseIdentity(reassigned), repo.identify("aabb", true, owner))
        coEvery { rfid.resolve("AABB", "rfid", owner.account, any()) } throws IOException("offline")
        assertEquals(WarehouseIdentity(eq, true), repo.identify("AABB", true, owner))
        coEvery { rfid.resolve("AABB", "rfid", owner.account, any()) } returns Response.error(404, okhttp3.ResponseBody.create(null, "{}"))
        assertTrue(runCatching { repo.identify("AABB", true, owner) }.exceptionOrNull() is IdentifierNotFound)
        val conflicting = journal.all(owner).single().copy(id = id(), equipment = reassigned)
        journal.save(conflicting)
        coEvery { rfid.resolve("AABB", "rfid", owner.account, any()) } throws IOException("offline")
        assertTrue(runCatching { repo.identify("AABB", true, owner) }.isFailure)
    }
    @Test fun refreshPreservesInputsAndUsesNewRevisionButFrozenCommandCannotRefresh() = runTest {
        val draft = draft(location = loc.id)
        coEvery { stocks.select(eq.id) } returns selected.copy(stock = stock.copy(stock_revision = 8))
        val refreshed = repo.refresh(draft.id)
        assertEquals(draft.quantity, refreshed.quantity); assertEquals(draft.location, refreshed.location)
        assertEquals(draft.reason, refreshed.reason); assertEquals(draft.reference, refreshed.reference)
        assertEquals(8L, repo.freeze(draft.id).command!!.expected_revision)
        assertTrue(runCatching { repo.refresh(draft.id) }.isFailure)
    }
    @Test fun newDraftRequiresExplicitLocationIncludingUnassignedAndServiceableInactiveStatusIsRejected() = runTest {
        val opened = repo.select(eq, owner)
        repo.edit(opened.id, quantity = "2", reason = "Eingang")
        assertFalse(repo.drafts().single().locationChosen)
        assertTrue(runCatching { repo.freeze(opened.id) }.isFailure)
        repo.edit(opened.id, changeLocation = true, location = null)
        assertTrue(repo.drafts().single().locationChosen)
        val command = repo.freeze(opened.id).command!!
        assertNull(command.location_id)
        for (status in listOf("in_maintenance", "retired")) {
            assertTrue(runCatching { warehousePreview(stock.copy(status = status), command) }.isFailure)
            val damaged = warehousePreview(stock.copy(status = status), command.copy(condition = "damaged"))
            assertEquals(status, damaged.status)
        }
    }
}
