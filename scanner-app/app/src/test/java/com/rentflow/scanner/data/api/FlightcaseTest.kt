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

class FlightcaseTest {
    private val gson = GsonBuilder().serializeNulls().create()
    private val api = mockk<FlightcaseApi>()
    private val rfid = mockk<RfidApi>()
    private val scope = mockk<LocationStockRepository>()
    private val journal = mockk<FlightcaseJournal>()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val caseId = id()
    private val equipment = id()
    private val extra = id()
    private val time = "2026-09-28T12:00:00Z"
    private val durable = mutableMapOf<RfidOwner, String>()
    private var writes = 0
    private val archived = mutableListOf<FlightcaseDraft>()
    private val header = FlightcaseHeader(caseId, owner.account.tenantId, "Lichtcase", "CASE-01", "Prüfung", true, 4, time, time)
    private val expected = FlightcaseItem(equipment, "Scheinwerfer", "ART-01", RfidSnapshot(equipment, 8, "AABB"), 3)
    private val snapshot = snapshot(listOf(expected))
    private val repo = FlightcaseRepository(api, rfid, scope, journal)
    init {
        coEvery { scope.owner() } returns owner
        every { journal.read(any()) } answers { durable[firstArg<RfidOwner>()]?.let { gson.fromJson(it, FlightcaseDraft::class.java) } }
        every { journal.save(any()) } answers { durable[firstArg<FlightcaseDraft>().owner] = gson.toJson(firstArg<FlightcaseDraft>()); writes++ }
        every { journal.archive(any()) } answers { archived += firstArg<FlightcaseDraft>() }
        every { journal.archives() } answers { archived }
        coEvery { api.snapshot(caseId, owner.account, any()) } returns Response.success(ApiResponse(snapshot, null))
    }
    private fun id() = UUID.randomUUID().toString()
    private fun hash(value: String) = MessageDigest.getInstance("SHA-256").digest(value.toByteArray()).joinToString("") { "%02x".format(it) }
    private fun snapshot(items: List<FlightcaseItem>): FlightcaseSnapshot {
        val manifest = JsonObject().apply { add("case", gson.toJsonTree(header)); add("items", gson.toJsonTree(items)) }.toString()
        return FlightcaseSnapshot(header, items, hash(manifest), manifest)
    }
    private fun report(command: FlightcaseCheck, frozen: FlightcaseSnapshot = snapshot): FlightcaseReport {
        val eqs = (frozen.items.map { it.equipment_id } + command.measurements.map { it.equipment_id } + command.observations.mapNotNull { it.equipment_id }).distinct().sorted()
        val lines = eqs.map { eq ->
            val item = frozen.items.find { it.equipment_id == eq } ?: FlightcaseItem(extra, "Zusatzartikel", "EXTRA", RfidSnapshot(extra, 9, "CCDD"), 0)
            val actual = command.measurements.find { it.equipment_id == eq }?.quantity
            FlightcaseCheckLine(eq, item.name, item.barcode, item.rfid, item.quantity, actual,
                actual?.let { maxOf(0L, item.quantity - it) } ?: 0L, actual?.let { maxOf(0L, it - item.quantity) } ?: 0L)
        }
        val complete = frozen.items.isNotEmpty() && lines.all { it.actual_quantity != null && it.missing_quantity == 0L && it.extra_quantity == 0L } && command.observations.all { row -> row.equipment_id != null && frozen.items.any { it.equipment_id == row.equipment_id } }
        val raw = FlightcaseReport(flightcaseReportId(owner.account.tenantId, command.operation_id), command.operation_id, owner.account.tenantId, caseId,
            owner.account.userId, time, if (complete) "complete" else "incomplete", frozen, lines, command.observations, command.notes, "", "")
        val manifest = gson.toJsonTree(raw).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        return raw.copy(sha256 = hash(manifest), manifest_json = manifest)
    }
    @Test fun confirmedAndPendingWorkspacesRemainIsolatedAcrossServerTenantAndActorChanges() = runTest {
        val start = repo.open(id = caseId); val command = repo.freeze(start.id).command!!
        coEvery { api.check(any(), any(), any(), any()) } returns Response.success(ApiResponse(report(command), null))
        val confirmed = repo.submit(start.id)
        val others = listOf(owner.copy(server = "https://production.invalid"),
            owner.copy(account = owner.account.copy(userId = id())),
            owner.copy(account = owner.account.copy(tenantId = id())))
        for (other in others) {
            coEvery { scope.owner() } returns other
            assertNull(repo.restore())
            val h = header.copy(tenant_id = other.account.tenantId)
            val manifest = JsonObject().apply { add("case", gson.toJsonTree(h)); add("items", gson.toJsonTree(snapshot.items)) }.toString()
            val otherSnapshot = snapshot.copy(`case` = h, manifest_json = manifest, sha256 = hash(manifest))
            coEvery { api.snapshot(caseId, other.account, RfidServer(other.server)) } returns Response.success(ApiResponse(otherSnapshot, null))
            val opened = repo.open(id = caseId); repo.quantity(opened.id, equipment, "9")
            assertEquals("9", repo.restore()!!.quantities[equipment])
            coEvery { scope.owner() } returns owner
            assertEquals(confirmed, repo.restore())
        }
        val pending = repo.open(id = caseId); val frozen = repo.freeze(pending.id)
        coEvery { scope.owner() } returns others.first()
        val b = repo.open(id = caseId); repo.quantity(b.id, equipment, "11")
        coEvery { scope.owner() } returns owner
        assertEquals(frozen, repo.restore())
        assertTrue(runCatching { repo.open(id = caseId) }.isFailure)
        assertEquals(frozen.command, repo.restore()!!.command)
    }
    @Test fun legacyJournalMigratesOnlyMatchingOwnerAndPreservesOtherAccountDrafts() {
        val context = mockk<android.content.Context>()
        val prefs = mockk<android.content.SharedPreferences>()
        val editor = mockk<android.content.SharedPreferences.Editor>()
        val values = mutableMapOf<String, String>()
        val staged = mutableMapOf<String, String?>()
        every { context.getSharedPreferences("flightcase_checks", any()) } returns prefs
        every { prefs.getString(any(), any()) } answers { values[firstArg()] }
        every { prefs.edit() } returns editor
        every { editor.putString(any(), any()) } answers { staged[firstArg()] = secondArg(); editor }
        every { editor.remove(any()) } answers { staged[firstArg()] = null; editor }
        every { editor.commit() } answers { staged.forEach { (key, value) -> if (value == null) values.remove(key) else values[key] = value }; staged.clear(); true }
        val legacy = FlightcaseDraft(id(), owner, snapshot, quantities = mapOf(equipment to "6"))
        values["current"] = gson.toJson(legacy)
        val actual = FlightcaseJournal(context)
        val other = owner.copy(server = "https://production.invalid")
        assertNull(actual.read(other)); assertTrue(values.containsKey("current"))
        val b = legacy.copy(id = id(), owner = other, quantities = mapOf(equipment to "8"))
        actual.save(b); assertEquals(b, actual.read(other)); assertTrue(values.containsKey("current"))
        assertEquals(legacy, actual.read(owner)); assertFalse(values.containsKey("current"))
        val restarted = FlightcaseJournal(context)
        assertEquals(legacy, restarted.read(owner)); assertEquals(b, restarted.read(other))
    }
    @Test fun coldRestartRetainsExplicitDraftAndRepeatedEpcNeitherCountsNorWritesAgain() = runTest {
        val start = repo.open(id = caseId)
        repo.quantity(start.id, equipment, "5")
        repo.observe(start.id, "aabb", true)
        val before = writes; repo.observe(start.id, "AABB", true); assertEquals(before, writes)
        val restarted = FlightcaseRepository(api, rfid, scope, journal).restore()!!
        assertEquals("5", restarted.quantities[equipment]); assertEquals(1, restarted.seen.size)
        assertNull(restarted.command); assertNull(restarted.receipt)
        coVerify(exactly = 0) { rfid.resolve(any(), any(), any(), any()); api.check(any(), any(), any(), any()) }
    }
    @Test fun tagOfNeighbouringCaseCanBeDroppedButListedArticleCannot() = runTest {
        val start = repo.open(id = caseId); val foreign = id()
        repo.observe(start.id, "AABB", true); repo.observe(start.id, "EEFF", true)
        val read = journal.read(owner)!!
        journal.save(read.copy(labels = read.labels + (foreign to "Pult"), quantities = mapOf(equipment to "7", foreign to "1"), seen = read.seen.map {
            if (it.observation.value == "EEFF") it.copy(observation = it.observation.copy(equipment_id = foreign, rfid_revision = 1), status = "known") else it }))
        fun key(tag: String) = journal.read(owner)!!.seen.single { it.observation.value == tag }.observation.key
        assertTrue(runCatching { repo.dismiss(start.id, setOf(key("AABB"))) }.isFailure)
        val result = repo.dismiss(start.id, setOf(key("EEFF")))
        assertEquals(listOf("AABB"), result.seen.map { it.observation.value }); assertFalse(foreign in result.labels)
        assertEquals(mapOf(equipment to "7"), result.quantities)
        assertEquals(listOf(equipment), repo.freeze(start.id).command!!.measurements.map { it.equipment_id })
    }
    @Test fun archivedEditableDraftResumesOfflineWithoutErasingQuantitiesOrFrozenPendingWork() = runTest {
        val first = repo.open(id = caseId); repo.quantity(first.id, equipment, "7"); repo.observe(first.id, "AABB", true)
        val second = repo.open(id = caseId)
        coEvery { api.snapshot(any(), any(), any()) } throws IOException("offline")
        val resumed = repo.resume(first.id)
        assertEquals("7", resumed.quantities[equipment]); assertEquals(1, resumed.seen.size)
        assertEquals(first.id, resumed.id); assertTrue(archived.any { it.id == second.id })
        repo.freeze(first.id)
        assertTrue(runCatching { repo.resume(second.id) }.isFailure)
        assertNotNull(journal.read(owner)!!.command)
    }
    @Test fun immutablePayloadSurvivesLostReplyAndAcknowledgementPreventsResubmit() = runTest {
        val start = repo.open(id = caseId); repo.quantity(start.id, equipment, "3")
        val frozen = repo.freeze(start.id); val command = frozen.command!!
        coEvery { api.check(any(), any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { repo.submit(start.id) }.isFailure)
        assertEquals(command, journal.read(owner)!!.command); assertNull(journal.read(owner)!!.receipt)
        assertTrue(runCatching { repo.quantity(start.id, equipment, "4") }.isFailure)
        val proof = report(command)
        coEvery { api.check(caseId, command, owner.account, RfidServer(owner.server)) } returns Response.success(ApiResponse(proof, null))
        val restarted = FlightcaseRepository(api, rfid, scope, journal)
        assertEquals(proof, restarted.submit(start.id).receipt)
        restarted.submit(start.id)
        coVerify(exactly = 2) { api.check(caseId, command, owner.account, RfidServer(owner.server)) }
    }
    @Test fun nullAndZeroQuantitiesRemainDifferentAndUnknownCannotBecomeComplete() = runTest {
        val start = repo.open(id = caseId)
        val unmeasured = repo.freeze(start.id).command!!
        assertNull(unmeasured.measurements.single().quantity)
        assertTrue(gson.toJsonTree(unmeasured).asJsonObject["measurements"].asJsonArray[0].asJsonObject["quantity"].isJsonNull)
        val zero = unmeasured.copy(measurements = listOf(FlightcaseMeasured(equipment, 0)))
        assertEquals(0L, report(unmeasured).lines.single().missing_quantity)
        assertEquals(3L, report(zero).lines.single().missing_quantity)
        report(zero).validate(zero, snapshot, owner.account)
        val unknown = zero.copy(measurements = listOf(FlightcaseMeasured(equipment, 3)), observations = listOf(FlightcaseObservation("barcode", "UNKNOWN", null)))
        val proof = report(unknown); proof.validate(unknown, snapshot, owner.account); assertEquals("incomplete", proof.status)
        assertTrue(runCatching { proof.copy(status = "complete").validate(unknown, snapshot, owner.account) }.isFailure)
    }
    @Test fun extrasResolveWithIdentityRevisionButStillRequireAnExplicitQuantity() = runTest {
        val start = repo.open(id = caseId); repo.observe(start.id, "CCDD", true)
        assertTrue(runCatching { repo.freeze(start.id) }.isFailure)
        coEvery { rfid.resolve("CCDD", "rfid", any(), any()) } returns Response.success(ApiResponse(EquipmentDto(extra, "EXTRA", "Zusatzartikel", rfid_tag = "CCDD"), null))
        coEvery { rfid.snapshot(extra, any(), any()) } returns Response.success(ApiResponse(RfidSnapshot(extra, 9, "CCDD"), null))
        val resolved = repo.resolveObservation(start.id, "rfid:CCDD")
        assertEquals(9L, resolved.seen.single().observation.rfid_revision)
        assertFalse(resolved.quantities.containsKey(extra))
        val c = repo.freeze(start.id).command!!
        assertNull(c.measurements.single { it.equipment_id == extra }.quantity)
        report(c).validate(c, snapshot, owner.account)
    }
    @Test fun aBorrowedDeviceIsRecognisedByTheTagOfItsOwner() = runTest {
        val start = repo.open(id = caseId); repo.observe(start.id, "CCDD", true)
        coEvery { rfid.resolve("CCDD", "rfid", any(), any()) } returns Response.success(ApiResponse(EquipmentDto(extra, "", "LED Bar",
            loan = EquipmentLoanDto("Meier", rfid_tag = "CCDD")), null))
        coEvery { rfid.snapshot(extra, any(), any()) } returns Response.success(ApiResponse(RfidSnapshot(extra, 0, null), null))
        val resolved = repo.resolveObservation(start.id, "rfid:CCDD")
        assertEquals(extra, resolved.seen.single().observation.equipment_id); assertEquals(0L, resolved.seen.single().observation.rfid_revision)
        assertEquals("LED Bar (Leihgerät von Meier)", resolved.labels[extra])
    }
    @Test fun unprovenOrTamperedReceiptNeverConfirmsOrClearsFrozenCommand() = runTest {
        val start = repo.open(id = caseId); val c = repo.freeze(start.id).command!!
        val proof = report(c)
        coEvery { api.check(any(), any(), any(), any()) } returns Response.success(ApiResponse(proof.copy(actor_id = id()), null))
        assertTrue(runCatching { repo.submit(start.id) }.isFailure)
        assertEquals(c, journal.read(owner)!!.command); assertNull(journal.read(owner)!!.receipt)
        assertTrue(runCatching { snapshot.copy(items = emptyList()).validate(owner.account.tenantId) }.isFailure)
        assertTrue(runCatching { proof.copy(manifest_json = "{}").validate(c, snapshot, owner.account) }.isFailure)
    }
    @Test fun lateForeignOwnerResponseCannotBecomeAnAcknowledgement() = runTest {
        val start = repo.open(id = caseId); val c = repo.freeze(start.id).command!!
        coEvery { api.check(any(), any(), any(), any()) } coAnswers {
            coEvery { scope.owner() } returns owner.copy(server = "https://other.invalid")
            Response.success(ApiResponse(report(c), null))
        }
        assertTrue(runCatching { repo.submit(start.id) }.isFailure)
        assertNull(journal.read(owner)!!.receipt); assertNull(repo.restore())
    }
    @Test fun cancelledFenceAllowsFreshSnapshotAndKeepsPriorEvidenceInArchive() = runTest {
        val start = repo.open(id = caseId); repo.quantity(start.id, equipment, "7"); val c = repo.freeze(start.id).command!!
        coEvery { api.resolveOperation(any(), any(), any(), any()) } throws IOException("lost resolver")
        assertTrue(runCatching { repo.resolvePending(start.id) }.isFailure); assertTrue(journal.read(owner)!!.resolving)
        assertTrue(runCatching { repo.submit(start.id) }.isFailure)
        val fence = FlightcaseResolution(c.operation_id, caseId, owner.account.tenantId, owner.account.userId, "check", "cancelled", time, gson.toJsonTree(c).asJsonObject, null)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } returns Response.success(ApiResponse(fence, null))
        repo.resolvePending(start.id)
        val fresh = repo.open(id = caseId)
        assertNotEquals(start.id, fresh.id); assertNull(fresh.command)
        assertEquals("7", archived.single().quantities[equipment]); assertEquals(c, archived.single().command)
    }
    @Test fun acceptedResolverValidatesOriginalProofWithoutRepostingTheCheck() = runTest {
        val start = repo.open(id = caseId); val c = repo.freeze(start.id).command!!
        val proof = report(c)
        val resolution = FlightcaseResolution(c.operation_id, caseId, owner.account.tenantId, owner.account.userId, "check", "accepted", time, gson.toJsonTree(c).asJsonObject, proof)
        coEvery { api.resolveOperation(any(), any(), any(), any()) } returns Response.success(ApiResponse(resolution, null))
        assertEquals(proof, repo.resolvePending(start.id).receipt)
        coVerify(exactly = 0) { api.check(any(), any(), any(), any()) }
    }
    @Test fun wireIncludesNullableMeasurementsAndEquipmentButOmitsAbsentRfidRevision() {
        val unknown = FlightcaseObservation("barcode", "UNKNOWN", null)
        val known = FlightcaseObservation("rfid", "AABB", equipment, 8)
        val a = gson.toJsonTree(unknown).asJsonObject; assertTrue(a["equipment_id"].isJsonNull); assertFalse(a.has("rfid_revision"))
        val b = gson.toJsonTree(known).asJsonObject; assertEquals(8, b["rfid_revision"].asInt)
        assertEquals(known, gson.fromJson(b, FlightcaseObservation::class.java))
        assertTrue(runCatching { gson.fromJson(a.apply { remove("equipment_id") }, FlightcaseObservation::class.java) }.isFailure)
    }
    @Test fun actualGoFlightcaseFixtureVerifiesSnapshotReportAndResolverManifest() {
        val path = System.getenv("FLIGHTCASE_WIRE_FIXTURE")
        org.junit.Assume.assumeTrue("Optional actual Go flightcase fixture", !path.isNullOrBlank())
        val o = JsonParser.parseString(java.io.File(path!!).readText().removePrefix("\uFEFF")).asJsonObject
        val account = QueueOwner(o["tenant_id"].asString, o["actor_id"].asString)
        val frozen = gson.fromJson(o["snapshot"], FlightcaseSnapshot::class.java)
        val c = gson.fromJson(o["check_command"], FlightcaseCheck::class.java)
        frozen.validate(account.tenantId)
        gson.fromJson(o["report"], FlightcaseReport::class.java).validate(c, frozen, account)
        gson.fromJson(o["resolution"], FlightcaseResolution::class.java).validate(c, frozen, account)
    }

    @Test fun detectedExtraRemainsIncompleteEvenWhenItsEnteredQuantityIsZero() {
        val c = FlightcaseCheck(id(), snapshot.`case`.revision, snapshot.sha256,
            listOf(FlightcaseMeasured(equipment, 3), FlightcaseMeasured(extra, 0)), listOf(FlightcaseObservation("rfid", "CCDD", extra, 9)), "")
        val proof = report(c); assertEquals("incomplete", proof.status); proof.validate(c, snapshot, owner.account)
        val manualOnly = c.copy(observations = emptyList())
        assertEquals("complete", report(manualOnly).status)
    }

}
