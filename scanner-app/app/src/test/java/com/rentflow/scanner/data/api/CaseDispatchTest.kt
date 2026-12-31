package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.data.preferences.QueueOwner
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class CaseDispatchTest {
    private val gson = GsonBuilder().serializeNulls().create()
    private fun id() = UUID.randomUUID().toString()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val eq = id(); private val caseId = id(); private val project = id(); private val allocation = id()
    private val time = "2026-09-28T12:00:00Z"
    private val header = FlightcaseHeader(caseId, owner.account.tenantId, "Lichtcase", "CASE", "", true, 1, time, time)
    private val item = FlightcaseItem(eq, "Lampe", "BAR", RfidSnapshot(eq, 0, "AABB"), 2)
    private val snapshot = run {
        val text = JsonObject().apply { add("case", gson.toJsonTree(header)); add("items", gson.toJsonTree(listOf(item))) }.toString()
        FlightcaseSnapshot(header, listOf(item), protocolSha(text.toByteArray()), text)
    }
    private val policy = CasePolicy(caseId, owner.account.tenantId, 0, "Standard", listOf(CasePolicyItem(eq, "mandatory")))
    private val dispatch = CaseDispatch(id(), owner.account.tenantId, caseId, project, owner.account.userId, 2, "prepared", false, time, time, "",
        snapshot, policy, listOf(CaseDispatchLine(eq, allocation, 2, null, 0, 0, 0, 0)), null)
    private fun signed(raw: CaseDispatchReceipt): CaseDispatchReceipt {
        val text = gson.toJsonTree(raw).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        return raw.copy(sha256 = protocolSha(text.toByteArray()), manifest_json = text)
    }
    private fun check(actual: Long?, bound: Long, level: String): Pair<CaseDispatch, CaseCheckReport> {
        val d = dispatch.copy(policy = policy.copy(items = listOf(CasePolicyItem(eq, level))), lines = if (bound == 0L) emptyList() else dispatch.lines.map { it.copy(quantity = bound) })
        val missing = actual?.let { maxOf(2 - it, 0) } ?: 0
        val kind = when { actual == null -> "uncounted"; actual != bound -> "binding"; missing > 0 -> "missing"; else -> "ok" }
        val severity = when(kind) { "uncounted", "binding" -> "blocker"; "missing" -> when(level) { "mandatory" -> "blocker"; "recommended" -> "warning"; else -> "info" }; else -> "none" }
        val raw = CaseCheckReport(id(), d.id, d.revision, owner.account.userId, time, severity != "blocker",
            listOf(CaseDecision(eq, level, 2, actual, bound, missing, severity, "$kind:$eq")), if (severity == "warning") listOf("$kind:$eq") else emptyList(),
            listOf(FlightcaseMeasured(eq, actual)), emptyList(), "", "")
        val text = gson.toJsonTree(raw).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        return d to raw.copy(sha256 = protocolSha(text.toByteArray()), manifest_json = text)
    }
    @Test fun exactActionWireAndNullableLocationsSurviveColdSerialization() {
        val commands = listOf(
            CaseDispatchCommand(id(), "prepare", 2), CaseDispatchCommand(id(), "cancel", 2),
            CaseDispatchCommand(id(), "replace", 2, lines = listOf(CasePlanLine(eq, allocation, 2, null)), notes = ""),
            CaseDispatchCommand(id(), "check", 2, measurements = listOf(FlightcaseMeasured(eq, null)), observations = emptyList()),
            CaseDispatchCommand(id(), "checkout", 2, check_id = id(), check_sha256 = "a".repeat(64), expected_stock_revisions = listOf(TransferRevision(eq, 0))),
            CaseDispatchCommand(id(), "return", 2, returns = listOf(CaseReturn(eq, 1, "damaged", null)), container_returned = false, expected_stock_revisions = listOf(TransferRevision(eq, 1))),
            CaseDispatchCommand(id(), "return", 2, container_returned = true))
        val extras = mapOf("prepare" to emptySet(), "cancel" to emptySet(), "replace" to setOf("lines", "notes"),
            "check" to setOf("measurements", "observations"), "checkout" to setOf("check_id", "check_sha256", "acknowledged_warning_ids", "expected_stock_revisions"),
            "return" to setOf("returns", "container_returned", "expected_stock_revisions"))
        commands.forEach { command ->
            val wire = gson.toJsonTree(command).asJsonObject
            assertEquals(setOf("operation_id", "action", "expected_revision") + extras.getValue(command.action), wire.keySet())
            assertEquals(command, gson.fromJson(wire, CaseDispatchCommand::class.java))
        }
        assertTrue(gson.toJsonTree(commands[2]).asJsonObject["lines"].asJsonArray[0].asJsonObject["from_location_id"].isJsonNull)
        assertTrue(gson.toJsonTree(commands[5]).asJsonObject["returns"].asJsonArray[0].asJsonObject["to_location_id"].isJsonNull)
    }
    @Test fun mandatoryDeficitBlocksRecommendedWarnsAndOptionalInforms() {
        listOf("mandatory" to false, "recommended" to true, "optional" to true).forEach { (level, eligible) ->
            val (d, r) = check(1, 1, level); r.validate(d); assertEquals(eligible, r.eligible)
        }
        listOf(check(null, 2, "optional"), check(1, 2, "recommended")).forEach { (d, r) -> r.validate(d); assertFalse(r.eligible) }
    }
    @Test fun HashValidButForgedDecisionCannotApproveMissingMandatoryPart() {
        val (d, report) = check(1, 1, "mandatory")
        val raw = report.copy(eligible = true, decisions = report.decisions.map { it.copy(severity = "none") })
        val text = gson.toJsonTree(raw).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        assertTrue(runCatching { raw.copy(sha256 = protocolSha(text.toByteArray()), manifest_json = text).validate(d) }.isFailure)
    }
    @Test fun malformedDetailDoesNotDefaultMissingCountersToZero() {
        val wire = gson.toJsonTree(dispatch).asJsonObject
        wire["lines"].asJsonArray[0].asJsonObject.remove("outstanding")
        assertTrue(runCatching { gson.fromJson(wire, CaseDispatch::class.java) }.isFailure)
    }
    @Test fun missingQuantityIsNotZeroAndRFIDNeverChangesAmounts() = runTest {
        val f = fixture(); f.save(CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch, measured = mapOf(eq to "7")))
        val w = f.repo.local().single(); val first = f.repo.observe(w.id, "aabb", true)
        assertEquals("7", first.measured[eq]); assertEquals(1, first.observations.size)
        val writes = f.writes; f.repo.observe(w.id, " AABB ", true); assertEquals(writes, f.writes)
        val reloaded = f.repo.read(w.id); assertEquals(first, reloaded)
    }
    @Test fun operationFrozenBeforeWireAndLostReplyRetryUsesExactIdentity() = runTest {
        val f = fixture(); val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch); f.save(w)
        val frozen = f.repo.freeze(w.id, "check"); val command = frozen.pending!!.command!!
        coEvery { f.api.command(any(), any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { f.repo.submit(w.id) }.isFailure)
        val restored = f.repo.read(w.id); assertEquals(command, restored.pending!!.command)
        assertTrue(runCatching { f.repo.freeze(w.id, "cancel") }.isFailure)
        assertTrue(runCatching { f.repo.submit(w.id) }.isFailure)
        coVerify(exactly = 2) { f.api.command(dispatch.id, command, owner.account, RfidServer(owner.server)) }
    }
    @Test fun cancelledFencePreservesEditableEvidenceAndResolverIntentSurvivesLoss() = runTest {
        val f = fixture(); val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch, measured = mapOf(eq to "1")); f.save(w)
        val p = f.repo.freeze(w.id, "check").pending!!
        coEvery { f.api.resolve(any(), any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { f.repo.resolve(w.id) }.isFailure); assertTrue(f.repo.read(w.id).pending!!.resolving)
        coVerify(exactly = 0) { f.api.command(any(), any(), any(), any()) }
        val proof = CaseResolution(p.operation, owner.account.tenantId, owner.account.userId, dispatch.id, "check", "cancelled", time, gson.toJsonTree(p.command).asJsonObject, null)
        coEvery { f.api.resolve(any(), any(), any(), any()) } returns Response.success(ApiResponse(proof, null))
        val done = f.repo.resolve(w.id); assertEquals("1", done.measured[eq]); assertEquals("cancelled", done.pending!!.resolution!!.outcome)
        val next = f.repo.freeze(w.id, "check"); assertNotEquals(p.operation, next.pending!!.operation)
    }
    @Test fun ownerSwitchCannotSendOrRestoreForeignWorkspace() = runTest {
        val f = fixture(); val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch); f.save(w)
        f.repo.freeze(w.id, "check")
        coEvery { f.scope.owner() } returns owner.copy(server = "https://other.invalid")
        assertTrue(f.repo.local().isEmpty()); assertTrue(runCatching { f.repo.submit(w.id) }.isFailure)
        coVerify(exactly = 0) { f.api.command(any(), any(), any(), any()) }
    }
    @Test fun storageFailureCannotProduceWireAndForeignResolutionCannotClearCommand() = runTest {
        val f = fixture(); val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch); f.save(w)
        val p = f.repo.freeze(w.id, "check").pending!!
        val bad = CaseResolution(p.operation, owner.account.tenantId, id(), dispatch.id, "check", "cancelled", time, gson.toJsonTree(p.command).asJsonObject, null)
        coEvery { f.api.resolve(any(), any(), any(), any()) } returns Response.success(ApiResponse(bad, null))
        assertTrue(runCatching { f.repo.resolve(w.id) }.isFailure)
        assertNull(f.repo.read(w.id).pending!!.resolution); assertTrue(f.repo.read(w.id).pending!!.resolving)
    }
    @Test fun acceptedResolutionArchivesProofBeforeNextCommandAndNeverCallsOriginalAgain() = runTest {
        val f = fixture(); val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch, measured = mapOf(eq to "2")); f.save(w)
        val p = f.repo.freeze(w.id, "check").pending!!
        val rawCheck = check(2, 2, "mandatory").second.copy(id = caseUuid(owner.account.tenantId, "case-dispatch-check:${p.operation}"), dispatch_revision = 3)
        val manifest = gson.toJsonTree(rawCheck).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        val report = rawCheck.copy(sha256 = protocolSha(manifest.toByteArray()), manifest_json = manifest)
        val receipt = signed(CaseDispatchReceipt(p.operation, owner.account.tenantId, owner.account.userId, "check", time, dispatch.copy(revision = 3, check = report), null, emptyList(), "", ""))
        val proof = CaseResolution(p.operation, owner.account.tenantId, owner.account.userId, dispatch.id, "check", "accepted", time, gson.toJsonTree(p.command).asJsonObject, receipt)
        coEvery { f.api.resolve(any(), any(), any(), any()) } returns Response.success(ApiResponse(proof, null))
        val accepted = f.repo.resolve(w.id); assertEquals(receipt, accepted.receipts.single())
        assertEquals(accepted, f.repo.submit(w.id)); coVerify(exactly = 0) { f.api.command(any(), any(), any(), any()) }
        assertEquals(3L, f.repo.freeze(w.id, "cancel").pending!!.command!!.expected_revision)
    }
    @Test fun actualGoAuthorityScannerAndProtocolWire() {
        val path = System.getenv("CASE_DISPATCH_WIRE") ?: return
        val root = JsonParser.parseString(java.io.File(path).readText()).asJsonObject
        var before = gson.fromJson(root["checked"] ?: root["prepared"], CaseDispatchReceipt::class.java).dispatch!!
        before.validate(before.tenant_id)
        val scanner = JsonParser.parseString(java.io.File(requireNotNull(System.getenv("CASE_SCANNER_WIRE"))).readText()).asJsonObject
        for (key in listOf("checkout", "partial_return", "items_returned", "returned")) {
            val ack = gson.fromJson(scanner[key], CaseMovementAck::class.java)
            val command = gson.fromJson(scanner["${key}_command"], CaseDispatchCommand::class.java)
            val account = QueueOwner(ack.receipt.tenant_id, ack.receipt.actor_id)
            val pending = PendingCaseAction(before.id, command = command, before = before,
                stocks = ack.receipt.movements.associate { it.equipment_id to it.before })
            ack.validate(pending, account)
            scanner["${key}_protocol"]?.takeUnless { it.isJsonNull }?.asJsonObject?.let { protocol ->
                val group = CaseGroupProof(ack.receipt, ack.events, protocol.getAsJsonObject("session")["id"].asString)
                verifyCaseProtocol(protocol, group, RfidOwner("https://fixture.invalid", account))
            }
            before = ack.receipt.dispatch!!
        }
    }
    private val png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC"
    private fun protocol(group: CaseGroupProof, signature: String?): JsonObject {
        val session = JsonObject().apply {
            addProperty("id", group.sessionId); addProperty("tenant_id", owner.account.tenantId); addProperty("started_by", owner.account.userId)
            addProperty("project_id", project); addProperty("session_type", "checkout"); addProperty("status", "completed")
            addProperty("items_count", 2); addProperty("ended_at", time); signature?.let { addProperty("signature_data", it) }
        }
        val raw = JsonObject().apply { add("session", session); add("events", gson.toJsonTree(group.events)); addProperty("finalized_at", time)
            add("signature_sha256", signature?.let { JsonPrimitive(signatureDigest(it)) } ?: JsonNull.INSTANCE) }
        val manifest = raw.toString(); raw.addProperty("sha256", protocolSha(manifest.toByteArray())); raw.addProperty("manifest_json", manifest); raw.add("photos", JsonArray()); return raw
    }
    @Test fun signatureAndExactFinalizeSurviveColdReloadAndLostResponseWithoutNewStockBooking() = runTest {
        val f = fixture()
        val receipt = signed(CaseDispatchReceipt(id(), owner.account.tenantId, owner.account.userId, "checkout", time, dispatch, null, emptyList(), "", ""))
        val event = JsonObject().apply { addProperty("id", id()); addProperty("quantity", 2) }
        val group = CaseGroupProof(receipt, listOf(event), id())
        val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch, groups = listOf(group)); f.save(w)
        val frozen = f.repo.prepareProtocol(w.id, receipt.operation_id, png).groups.single()
        val request = frozen.finalizeRequest!!
        assertEquals(png, f.repo.read(w.id).groups.single().finalizeRequest!!.signature_data)
        coEvery { f.protocols.finalize(group.sessionId, request, owner.account, RfidServer(owner.server)) } throws IOException("accepted but response lost")
        assertTrue(runCatching { f.repo.protocol(w.id, receipt.operation_id) }.isFailure)
        assertEquals(request, f.repo.read(w.id).groups.single().finalizeRequest)
        assertTrue(runCatching { f.repo.prepareProtocol(w.id, receipt.operation_id, null) }.isFailure)
        val proof = protocol(frozen, png)
        coEvery { f.protocols.finalize(group.sessionId, request, owner.account, RfidServer(owner.server)) } returns Response.success(ApiResponse(proof, null))
        assertEquals(proof, f.repo.protocol(w.id, receipt.operation_id).groups.single().protocol)
        f.repo.protocol(w.id, receipt.operation_id)
        coVerify(exactly = 2) { f.protocols.finalize(group.sessionId, request, owner.account, RfidServer(owner.server)) }
        coVerify(exactly = 0) { f.api.command(any(), any(), any(), any()); f.api.movement(any(), any(), any(), any()) }
    }
    @Test fun signedProtocolRejectsHashValidMissingSignatureAndDifferentEventEvidence() {
        val receipt = signed(CaseDispatchReceipt(id(), owner.account.tenantId, owner.account.userId, "checkout", time, dispatch, null, emptyList(), "", ""))
        val event = JsonObject().apply { addProperty("id", id()); addProperty("quantity", 2) }
        val group = CaseGroupProof(receipt, listOf(event), id(), finalizeRequest = FinalizeBookingRequest("checkout", project, listOf(event["id"].asString), png))
        verifyCaseProtocol(protocol(group, png), group, owner)
        assertTrue(runCatching { verifyCaseProtocol(protocol(group, null), group, owner) }.isFailure)
        val other = group.copy(events = listOf(event.deepCopy().apply { addProperty("id", id()) }))
        assertTrue(runCatching { verifyCaseProtocol(protocol(other, png), group, owner) }.isFailure)
        assertTrue(runCatching { verifyCaseProtocol(protocol(group, png), group, owner.copy(account = owner.account.copy(userId = id()))) }.isFailure)
    }
    @Test fun editedCountOrAdditionalRFIDRequiresFreshAcceptedCheck() {
        val (d, report) = check(2, 2, "mandatory")
        val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = d.copy(check = report), measured = mapOf(eq to "2"))
        assertTrue(caseCheckIsCurrent(w))
        assertFalse(caseCheckIsCurrent(w.copy(measured = mapOf(eq to "1"))))
        assertFalse(caseCheckIsCurrent(w.copy(observations = listOf(FlightcaseSeen(FlightcaseObservation("rfid", "AABB", eq, 0), "known")))))
        assertTrue(runCatching { buildCaseAction(w.copy(measured = mapOf(eq to "1")), id(), "checkout") }.isFailure)
    }
    @Test fun removingObservationPersistsWithoutChangingCountsAndRequiresNewCheck() = runTest {
        val f = fixture(); val (d, original) = check(2, 2, "mandatory")
        val observation = FlightcaseObservation("rfid", "AABB", eq, 0)
        val raw = original.copy(observations = listOf(observation))
        val text = gson.toJsonTree(raw).asJsonObject.apply { remove("sha256"); remove("manifest_json") }.toString()
        val report = raw.copy(sha256 = protocolSha(text.toByteArray()), manifest_json = text)
        val w = CaseWorkspace(id(), owner, snapshot, policy, dispatch = d.copy(check = report), measured = mapOf(eq to "2"), observations = listOf(FlightcaseSeen(observation, "known")))
        f.save(w); assertTrue(caseCheckIsCurrent(w))
        val removed = f.repo.removeObservation(w.id, observation.key)
        assertEquals("2", removed.measured[eq]); assertTrue(removed.observations.isEmpty()); assertFalse(caseCheckIsCurrent(removed))
        assertEquals(removed, f.repo.read(w.id))
        assertTrue(runCatching { buildCaseAction(removed, id(), "checkout") }.isFailure)
        val pending = f.repo.freeze(w.id, "check")
        assertTrue(pending.pending!!.command!!.observations.isEmpty())
        assertEquals(2L, pending.pending!!.command!!.measurements.single().quantity)
        assertTrue(runCatching { f.repo.removeObservation(w.id, observation.key) }.isFailure)
    }
    private fun fixture() = Fixture()
    private inner class Fixture {
        val api = mockk<CaseDispatchApi>(); val scope = mockk<LocationStockRepository>(); private val journal = mockk<CaseDispatchJournal>()
        private val values = mutableMapOf<String, String>(); var writes = 0
        val protocols = mockk<BookingProtocolApi>()
        val repo = CaseDispatchRepository(api, mockk(), mockk(), scope, journal, protocols)
        init {
            coEvery { scope.owner() } returns owner
            every { journal.all(any()) } answers { values.values.map { gson.fromJson(it, CaseWorkspace::class.java) }.filter { it.owner == firstArg<RfidOwner>() } }
            every { journal.save(any()) } answers { val w = firstArg<CaseWorkspace>(); values[w.id] = gson.toJson(w); writes++ }
        }
        fun save(w: CaseWorkspace) { journal.save(w) }
    }
}
