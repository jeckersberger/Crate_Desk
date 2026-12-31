package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.ui.inventory.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class StockCountTest {
    private val api = mockk<StockCountApi>()
    private val rfid = mockk<RfidApi>()
    private val stock = mockk<LocationStockRepository>()
    private val journal = mockk<CountJournal>()
    private val gson = GsonBuilder().serializeNulls().create()
    private val account = QueueOwner(UUID.randomUUID().toString(), UUID.randomUUID().toString())
    private val owner = RfidOwner("https://fixture.invalid", account)
    private val id = UUID.randomUUID().toString()
    private val eq = UUID.randomUUID().toString()
    private val loc = UUID.randomUUID().toString()
    private val time = "2026-09-28T12:00:00Z"
    private val header = CountHeader(account.tenantId, id, "in_progress", 1, listOf(null, loc), "all", 1, 2, 0, account.userId, time, null, null, "")
    private val baseline = LocationStock(eq, 5, 10, 8, 2, 0, 0, 8, 2, emptyList(), true, false, "good", "available", JsonArray())
    private val lines = listOf(CountLine(eq, null, 5, 8, 2, null, null, null, null, ""), CountLine(eq, loc, 5, 0, 0, null, null, null, null, ""))
    private val detail = CountDetail(header, listOf(CountEquipment(eq, "Artikel", "", time, baseline)), lines, null)
    private var durable = gson.toJson(CountWorkspace(owner, detail, emptyList()))
    private var starting: String? = null
    private var writes = 0
    private val repo: StockCountRepository
    init {
        coEvery { stock.owner() } returns owner
        every { journal.read() } answers { gson.fromJson(durable, CountWorkspace::class.java) }
        every { journal.save(any()) } answers { durable = gson.toJson(firstArg<CountWorkspace>()); writes++ }
        every { journal.cached(any(), any()) } returns null
        every { journal.saveResolution(any()) } just Runs
        every { journal.start() } answers { starting?.let { gson.fromJson(it, PendingCountStart::class.java) } }
        every { journal.saveStart(any()) } answers { starting = gson.toJson(firstArg<PendingCountStart>()) }
        every { journal.clearStart() } answers { starting = null }
        coEvery { stock.catalog() } returns listOf(StockLocation(loc, account.tenantId, "A", null, true))
        repo = StockCountRepository(api, rfid, stock, journal)
        coEvery { api.detail(any(), any(), any()) } coAnswers { Response.success(ApiResponse(journal.read()!!.detail, null)) }
    }
    private fun receipt(c: CountCommand): CountReceipt {
        val current = journal.read()!!.detail
        val line = current.lines.single { it.equipment_id == c.equipment_id && it.location_id == c.location_id }
        val changed = line.copy(measured_available = c.measured_available, measured_blocked = c.measured_blocked, recorded_by = account.userId, recorded_at = time, notes = c.notes)
        return CountReceipt(c.operation_id, c.action, id, account.userId, time, c.reason,
            current.check.copy(revision = c.expected_revision + 1, measured_line_count = current.lines.count { it.measured_available != null } + if (line.measured_available == null) 1 else 0), listOf(changed), emptyList())
    }
    @Test fun multipleOfflineLinesSurviveRestartAndSynchronizeInOrder() = runTest {
        repo.measure(lines[0].key, 0, 3); repo.measure(lines[1].key, 12, 0)
        val frozen = journal.read()!!.pending.map { it.command }
        assertEquals(listOf(1L, 2L), frozen.map { it.expected_revision })
        coEvery { api.command(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(secondArg()), null)) }
        val restarted = StockCountRepository(api, rfid, stock, journal)
        val result = restarted.sync()
        assertTrue(result.pending.isEmpty()); assertEquals(2, result.proofs.size)
        assertEquals(0L, result.detail.lines[0].measured_available)
        assertEquals(12L, result.detail.lines[1].measured_available)
        coVerifyOrder { api.command(id, frozen[0], account, any()); api.command(id, frozen[1], account, any()) }
    }
    @Test fun lostResponseReplaysImmutableCommand() = runTest {
        repo.measure(lines[0].key, 0, 0)
        val frozen = journal.read()!!.pending.single().command
        coEvery { api.command(any(), any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { repo.sync() }.isFailure)
        assertEquals(frozen, journal.read()!!.pending.single().command)
        coEvery { api.command(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(secondArg()), null)) }
        repo.sync(); coVerify(exactly = 2) { api.command(id, frozen, account, any()) }
    }
    @Test fun acceptedProofPrecedesRefreshAndNeverPostsTwice() = runTest {
        repo.measure(lines[0].key, 8, 2)
        coEvery { api.command(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(secondArg()), null)) }
        coEvery { api.detail(any(), any(), any()) } throws IOException("refresh")
        assertTrue(runCatching { repo.sync() }.isFailure)
        assertTrue(journal.read()!!.pending.isEmpty()); assertEquals(1, journal.read()!!.proofs.size)
        runCatching { repo.sync() }; coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
    }
    @Test fun malformedReceiptAndConflictRetainPending() = runTest {
        repo.measure(lines[0].key, 0, 0)
        coEvery { api.command(any(), any(), any(), any()) } coAnswers { Response.success(ApiResponse(receipt(secondArg()).copy(actor_id = eq), null)) }
        assertTrue(runCatching { repo.sync() }.isFailure); assertEquals(1, journal.read()!!.pending.size)
        coEvery { api.command(any(), any(), any(), any()) } returns Response.error(409, "conflict".toResponseBody())
        assertTrue(runCatching { repo.sync() }.isFailure); assertEquals(1, journal.read()!!.pending.size)
    }
    @Test fun accountAndServerSwitchBlockRestoreAndSending() = runTest {
        repo.measure(lines[0].key, 0, 0)
        coEvery { stock.owner() } returns owner.copy(server = "https://other.invalid")
        assertTrue(runCatching { repo.restore() }.isFailure); assertTrue(runCatching { repo.sync() }.isFailure)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun nullSelectorIsExplicitAndZeroIsNotBlank() {
        val c = CountCommand(UUID.randomUUID().toString(), "measure", 1, eq, null, 0, 0)
        val json = gson.toJsonTree(c).asJsonObject
        assertTrue(json.has("location_id") && json["location_id"].isJsonNull)
        assertEquals(0L, measuredQuantity("0")); assertNull(measuredQuantity(" "))
        assertTrue(runCatching { CountMeasurementDraft("", "0").measured() }.isFailure)
        assertTrue(runCatching { measuredQuantity("2147483648") }.isFailure)
    }
    @Test fun everyActionEmitsOnlyApplicableWireFields() {
        val base = setOf("operation_id", "action", "expected_revision")
        for (action in listOf("measure", "include_equipment", "recount_equipment", "complete", "cancel")) {
            val c = CountCommand(UUID.randomUUID().toString(), action, 1, eq, null, 0, 0, notes = "scan", reason = "approval")
            val fields = gson.toJsonTree(c).asJsonObject.keySet()
            val expected = when (action) {
                "measure" -> base + setOf("equipment_id", "location_id", "measured_available", "measured_blocked", "notes")
                "complete", "cancel" -> base + "reason"
                else -> base + setOf("equipment_id", "reason")
            }
            assertEquals(action, expected, fields)
        }
    }
    @Test fun omittedMeasuredFieldsCannotBecomeZero() {
        val json = gson.toJsonTree(detail).asJsonObject
        json["lines"].asJsonArray[0].asJsonObject.remove("measured_available")
        assertTrue(runCatching { gson.fromJson(json, CountDetail::class.java) }.isFailure)
    }
    @Test fun createPersistsNullableScopeAndLostResponseReplay() = runTest {
        coEvery { api.create(any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { repo.start(listOf(null, loc), "scope") }.isFailure)
        val frozen = journal.start()!!.command
        assertTrue(gson.toJsonTree(frozen).asJsonObject["location_ids"].asJsonArray[0].isJsonNull)
        assertFalse(gson.toJsonTree(frozen).asJsonObject.has("equipment_ids"))
        val createdId = createdCountId(account.tenantId, frozen.operation_id)
        val createdHeader = header.copy(id = createdId, notes = "scope")
        coEvery { api.create(any(), any(), any()) } answers { Response.success(ApiResponse(CountReceipt(frozen.operation_id, "create", createdId, account.userId, time, "", createdHeader, emptyList(), emptyList()), null)) }
        coEvery { api.detail(createdId, any(), any()) } returns Response.success(ApiResponse(detail.copy(check = createdHeader), null))
        val result = repo.retryStart(); assertEquals(createdId, result.detail.check.id); assertNull(starting)
        coVerify(exactly = 2) { api.create(frozen, account, any()) }
    }
    @Test fun completeRequiresAllMeasuredAndPendingDrained() = runTest {
        assertTrue(runCatching { repo.management("complete", reason = "count") }.isFailure)
        repo.measure(lines[0].key, 0, 0)
        assertTrue(runCatching { repo.management("cancel", reason = "cancel") }.isFailure)
    }
    @Test fun cancelReceiptSavedBeforeRefreshFailure() = runTest {
        repo.management("cancel", reason = "wrong scope")
        val command = journal.read()!!.pending.single().command
        coEvery { api.command(any(), any(), any(), any()) } returns Response.success(ApiResponse(CountReceipt(command.operation_id, "cancel", id, account.userId, time, command.reason,
            header.copy(status = "cancelled", revision = 2), emptyList(), emptyList()), null))
        coEvery { api.detail(any(), any(), any()) } throws IOException("offline refresh")
        assertTrue(runCatching { repo.sync() }.isFailure)
        assertNotNull(journal.read()!!.pending.single().receipt)
        runCatching { repo.sync() }
        coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
    }
    @Test fun recountProvesMeasurementResetAndCannotReplayAsMeasure() = runTest {
        repo.management("recount_equipment", eq)
        val c = journal.read()!!.pending.single().command
        val receipt = CountReceipt(c.operation_id, c.action, id, account.userId, time, "", header.copy(revision = 2), lines, emptyList())
        receipt.validate(c, detail, account)
        assertTrue(runCatching { receipt.copy(lines = lines.map { it.copy(measured_available = 0, measured_blocked = 0) }).validate(c, detail, account) }.isFailure)
    }
    @Test fun completionChecksPhysicalDeltaAndRejectsStatusOnlySuccess() {
        val measured = lines.map { it.copy(measured_available = it.expected_available, measured_blocked = it.expected_blocked, recorded_by = account.userId, recorded_at = time) }
        val before = detail.copy(lines = measured)
        val c = CountCommand(UUID.randomUUID().toString(), "complete", 1, reason = "count")
        val receipt = CountReceipt(c.operation_id, c.action, id, account.userId, time, c.reason,
            header.copy(revision = 2, status = "completed", completed_by = account.userId, completed_at = time), measured,
            listOf(CountChange(eq, baseline, baseline.copy(stock_revision = 6))))
        receipt.validate(c, before, account)
        assertTrue(runCatching { receipt.copy(changes = emptyList()).validate(c, before, account) }.isFailure)
        assertTrue(runCatching { receipt.copy(changes = listOf(CountChange(eq, baseline, baseline.copy(stock_revision = 6, unassigned_available = 7)))).validate(c, before, account) }.isFailure)
    }
    @Test fun definitiveConflictMayBeExplicitlyDiscardedButUnknownAcceptanceCannot() = runTest {
        repo.measure(lines[0].key, 0, 0)
        coEvery { api.command(any(), any(), any(), any()) } returns Response.error(409, "conflict".toResponseBody())
        runCatching { repo.sync() }; assertTrue(journal.read()!!.pending.single().rejected)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } coAnswers {
            val request = secondArg<CountResolveRequest>()
            Response.success(ApiResponse(CountResolution(firstArg(), id, account.userId, account.tenantId, "measure", "cancelled", "a".repeat(64), time, request.command, null), null))
        }
        assertTrue(repo.discardRejected().pending.isEmpty())
        repo.measure(lines[0].key, 0, 0)
        coEvery { api.command(any(), any(), any(), any()) } throws IOException("unknown")
        runCatching { repo.sync() }
        coEvery { api.resolveOperation(any(), any(), any(), any()) } throws IOException("resolution lost")
        assertTrue(runCatching { repo.discardRejected() }.isFailure)
    }
    @Test fun aBorrowedDeviceIsNotCounted() = runTest {
        coEvery { rfid.resolve("LEIH", "barcode", any(), any()) } returns Response.success(ApiResponse(EquipmentDto(UUID.randomUUID().toString(), "", "LED Bar",
            loan = EquipmentLoanDto("Meier", barcode = "LEIH")), null))
        assertEquals("Das ist ein Leihgerät. Leihgeräte gehören nicht zur Inventur.", runCatching { repo.resolve("LEIH", false) }.exceptionOrNull()?.message)
    }
    @Test fun sharedBarcodeNeverSelectsArbitraryEquipment() = runTest {
        val second = UUID.randomUUID().toString()
        val equipment = listOf(detail.equipment.single().copy(barcode = "SHARED"), detail.equipment.single().copy(equipment_id = second, barcode = "SHARED", baseline = baseline.copy(equipment_id = second)))
        val many = detail.copy(check = header.copy(equipment_count = 2, line_count = 4), equipment = equipment,
            lines = lines + lines.map { it.copy(equipment_id = second) })
        journal.save(CountWorkspace(owner, many, emptyList()))
        assertTrue(runCatching { repo.resolve("SHARED", false) }.isFailure)
        coVerify(exactly = 0) { rfid.resolve(any(), any(), any(), any()) }
    }
    @Test fun coldRestartRestoresDraftsFrozenMappingsAndDistinctObservationsOffline() = runTest {
        journal.save(journal.read()!!.copy(detail = detail.copy(equipment = listOf(detail.equipment.single().copy(rfid = RfidSnapshot(eq, 2, "AABB"))))))
        repo.updateCapture(id) { it.withDraft(lines[0].key, "13", "0").copy(capture = it.withDraft(lines[0].key, "13", "0").captureState.copy(locationChosen = true, stockClass = "available")) }
        repo.updateCapture(id) { it.observe("aabb").observe("AABB").observe("CCDD") }
        val beforeDuplicate = writes
        repo.updateCapture(id) { it.observe("AABB") }
        assertEquals(beforeDuplicate, writes)
        val restarted = StockCountRepository(api, rfid, stock, journal)
        val restored = restarted.open(id)
        assertEquals("13", restored.captureState.drafts[lines[0].key]!!.available)
        assertEquals(2, restored.captureState.observations.size)
        assertEquals(listOf("identified", "unresolved"), restored.captureState.observations.map { it.status })
        assertTrue(restored.pending.isEmpty()); assertNull(restored.detail.lines[0].measured_available)
        coVerify(exactly = 0) { api.detail(any(), any(), any()); rfid.resolve(any(), any(), any(), any()) }
    }
    @Test fun repeatedTagAcrossLocationsBecomesConflictUntilExplicitExclusion() = runTest {
        repo.updateCapture(id) { it.copy(capture = CountCapture(locationChosen = true, stockClass = "available")).observe("AABB") }
        val w = repo.updateCapture(id) { it.copy(capture = it.captureState.copy(locationId = loc)).observe("AABB") }
        assertEquals(listOf("conflict", "conflict"), w.captureState.observations.map { it.status })
        val cleared = conflicts(w.captureState.observations.mapIndexed { i, row -> if (i == 0) row.copy(status = "excluded", exclusionReason = "Falscher Ort") else row })
        assertEquals("unresolved", cleared[1].status)
        assertTrue(runCatching { repo.management("complete", reason = "test") }.isFailure)
    }
    @Test fun cancelledResolutionFencesOnlyHeadPreservesDraftAndQuarantinesRevisionChain() = runTest {
        repo.measure(lines[0].key, 4, 0); repo.measure(lines[1].key, 2, 0)
        val original = journal.read()!!.pending.map { it.command }
        coEvery { api.resolveOperation(any(), any(), any(), any()) } coAnswers {
            val request = secondArg<CountResolveRequest>()
            Response.success(ApiResponse(CountResolution(firstArg(), id, account.userId, account.tenantId, "measure", "cancelled", "b".repeat(64), time, request.command, null), null))
        }
        val result = repo.resolvePending()
        assertEquals(original[1], result.pending.single().command); assertTrue(result.pending.single().needsResolution)
        assertEquals("4", result.captureState.drafts[lines[0].key]!!.available)
        assertTrue(runCatching { repo.sync() }.isFailure)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun acceptedResolutionAfterLostResponseStoresProofAndNeverResendsBooking() = runTest {
        repo.measure(lines[0].key, 3, 0)
        val command = journal.read()!!.pending.single().command
        val proof = receipt(command)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } throws IOException("lost resolver response")
        assertTrue(runCatching { repo.resolvePending() }.isFailure)
        assertTrue(journal.read()!!.pending.single().needsResolution)
        assertTrue(runCatching { repo.sync() }.isFailure)
        assertEquals(command, journal.read()!!.pending.single().command)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } coAnswers {
            Response.success(ApiResponse(CountResolution(command.operation_id, id, account.userId, account.tenantId, "measure", "accepted", "c".repeat(64), time, secondArg<CountResolveRequest>().command, proof), null))
        }
        repo.resolvePending()
        val restarted = StockCountRepository(api, rfid, stock, journal)
        assertEquals(proof, restarted.restore()!!.pending.single().receipt)
        assertTrue(restarted.sync().pending.isEmpty())
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun resolverWrongOwnerOrChangedEchoCannotClearAnything() = runTest {
        repo.measure(lines[0].key, 3, 0)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } coAnswers {
            Response.success(ApiResponse(CountResolution(firstArg(), id, UUID.randomUUID().toString(), account.tenantId, "measure", "cancelled", "d".repeat(64), time, secondArg<CountResolveRequest>().command, null), null))
        }
        assertTrue(runCatching { repo.resolvePending() }.isFailure); assertEquals(1, journal.read()!!.pending.size)
        coEvery { stock.owner() } returns owner.copy(server = "https://other.invalid")
        assertTrue(runCatching { repo.restore() }.isFailure)
        assertTrue(runCatching { repo.resolvePending() }.isFailure)
    }

    @Test fun missingLegacyRfidSnapshotIsUnknownAndMultipleFrozenMatchesAmbiguous() = runTest {
        val first = journal.read()!!.copy(capture = CountCapture(locationChosen = true, stockClass = "blocked")).observe("AABB")
        assertEquals("unresolved", first.captureState.observations.single().status)
        val second = UUID.randomUUID().toString()
        val rows = listOf(detail.equipment.single().copy(rfid = RfidSnapshot(eq, 1, "AABB")), detail.equipment.single().copy(equipment_id = second, rfid = RfidSnapshot(second, 2, "AABB")))
        val ambiguous = first.copy(detail = detail.copy(equipment = rows), capture = CountCapture(locationChosen = true, stockClass = "available")).observe("AABB")
        assertEquals("ambiguous", ambiguous.captureState.observations.single().status); assertNull(ambiguous.captureState.observations.single().equipmentId)
    }
    @Test fun resolverWireRequiresNullTargetAndSemanticUnmodifiedCommand() {
        val create = CountCreate(UUID.randomUUID().toString(), listOf(null, loc))
        val request = CountResolveRequest(null, gson.toJsonTree(create).asJsonObject)
        assertTrue(gson.toJsonTree(request).asJsonObject["count_id"].isJsonNull)
        val resolution = CountResolution(create.operation_id, createdCountId(account.tenantId, create.operation_id), account.userId, account.tenantId,
            "create", "cancelled", "f".repeat(64), time, request.command, null)
        gson.fromJson(gson.toJson(resolution), CountResolution::class.java).validate(request, account)
        val malformed = gson.toJsonTree(resolution).asJsonObject; malformed.remove("receipt")
        assertTrue(runCatching { gson.fromJson(malformed, CountResolution::class.java) }.isFailure)
        val altered = request.command.deepCopy().apply { addProperty("notes", "changed") }
        assertTrue(runCatching { resolution.copy(command = altered).validate(request, account) }.isFailure)
    }

    @Test fun actualGoCountAndResolutionFixturesWhenProvided() {
        val path = System.getenv("COUNT_WIRE_FIXTURE")
        org.junit.Assume.assumeTrue("Optional external Go HTTP fixture", !path.isNullOrBlank())
        val fixture = JsonParser.parseString(java.io.File(path!!).readText(Charsets.UTF_8).removePrefix("\uFEFF")).asJsonObject
        val detail = gson.fromJson(fixture["detail"], CountDetail::class.java)
        val refreshed = gson.fromJson(fixture["refreshed"], CountDetail::class.java)
        assertTrue(detail.equipment.any { it.rfid != null }); assertTrue(refreshed.equipment.any { it.rfid != null })
        for (key in listOf("accepted", "cancelled", "cancelled_create")) {
            val proof = gson.fromJson(fixture[key], CountResolution::class.java)
            val target = if (proof.action == "create") null else proof.count_id
            proof.validate(CountResolveRequest(target, proof.command), QueueOwner(proof.tenant_id, proof.actor_id))
        }
    }

    @Test fun clearingLocationConflictNeverPromotesUnverifiedOnlineMapping() {
        val unresolved = CountObservation("AABB", null, "available", eq, "unresolved", time, "Mapping not frozen")
        val conflict = conflicts(listOf(unresolved, unresolved.copy(locationId = loc)))
        assertTrue(conflict.all { it.status == "conflict" })
        val cleared = conflicts(conflict.mapIndexed { index, row -> if (index == 1) row.copy(status = "excluded", exclusionReason = "wrong location") else row })
        assertEquals("unresolved", cleared.first().status)
    }

}
