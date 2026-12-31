package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.EquipmentStatus
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.util.UUID
import java.io.IOException

class TransferTest {
    private fun id() = UUID.randomUUID().toString()
    private val tenant = id(); private val actor = id(); private val eq = id(); private val from = id(); private val to = id(); private val transfer = id(); private val lineId = id()
    private val account = QueueOwner(tenant, actor); private val owner = RfidOwner("https://fixture.invalid", account)
    private val time = "2026-09-28T12:00:00Z"
    private val stock = LocationStock(eq, 4, 10, 10, 0, 0, 0, 0, 0, listOf(LocationBalance(from, 10, 0)), true, false, "good", "available", JsonArray())
    private val line = TransferLine(lineId, eq, from, to, "available", 4, "Box", "", 0, 0, 0, 0, 0, 0, 0)
    private val header = TransferHeader(transfer, tenant, "planned", 1, 1, actor, time, null, null, null, null, "")
    private val detail = TransferDetail(header, listOf(line), listOf(TransferEquipment(eq, stock)), null)
    private val api = mockk<StockTransferApi>(); private val locations = mockk<LocationStockRepository>(); private val rfid = mockk<RfidApi>(); private val journal = mockk<TransferJournal>()
    private val gson = GsonBuilder().serializeNulls().create()
    private var durable = gson.toJson(TransferWorkspace(owner, listOf(StockLocation(from, tenant, "A", null, true), StockLocation(to, tenant, "B", null, true)), detail))
    private var server = detail
    private val repo: StockTransferRepository
    init {
        coEvery { locations.owner() } returns owner
        every { journal.read() } answers { gson.fromJson(durable, TransferWorkspace::class.java) }
        every { journal.save(any()) } answers { durable = gson.toJson(firstArg<TransferWorkspace>()) }
        coEvery { api.detail(any(), any(), any()) } answers { Response.success(ApiResponse(server, null)) }
        repo = StockTransferRepository(api, locations, rfid, journal)
    }
    private fun command(action: String, revision: Long = 1, items: List<TransferItem> = emptyList(), stockRevision: Long = 4) = TransferCommand(id(), action, revision, "physical count", if (action == "cancel") emptyList() else listOf(TransferRevision(eq, stockRevision)), items)
    private fun dispatched(c: TransferCommand): TransferReceipt {
        val after = stock.copy(stock_revision = 5, quantity_available = 6, locations = listOf(LocationBalance(from, 6, 0)), quantity_in_transit = 4)
        return TransferReceipt(c.operation_id, c.action, transfer, actor, time, c.reason, header.copy(revision = 2, status = "in_transit", dispatched_by = actor, dispatched_at = time), listOf(line.copy(quantity_dispatched = 4, quantity_in_transit = 4)), listOf(CountChange(eq, stock, after)))
    }
    @Test fun everyActionHasExactWireFieldsAndExplicitZeroBlocked() {
        val base = setOf("operation_id", "action", "expected_revision", "reason")
        for (action in listOf("dispatch", "receive", "return_to_source", "resolve_loss", "cancel")) {
            val c = command(action, items = if (action in listOf("receive", "return_to_source", "resolve_loss")) listOf(TransferItem(lineId, 2, 0, 2)) else emptyList())
            val json = gson.toJsonTree(c).asJsonObject
            val expected = base + (if (action != "cancel") setOf("expected_stock_revisions") else emptySet()) + (if (c.items.isNotEmpty()) setOf("items") else emptySet())
            assertEquals(action, expected, json.keySet())
            if (action == "receive") { val item = json["items"].asJsonArray[0].asJsonObject; assertEquals(setOf("line_id", "quantity_available", "quantity_blocked"), item.keySet()); assertEquals(0, item["quantity_blocked"].asInt) }
            if (action == "resolve_loss") assertEquals(setOf("line_id", "quantity"), json["items"].asJsonArray[0].asJsonObject.keySet())
        }
    }
    @Test fun fractionalRevisionAndMissingTransitLineProofAreRejected() {
        val json = gson.toJsonTree(detail).asJsonObject
        json["transfer"].asJsonObject.addProperty("revision", 1.5)
        assertTrue(runCatching { gson.fromJson(json, TransferDetail::class.java) }.isFailure)
        json["transfer"].asJsonObject.addProperty("revision", 1)
        json["lines"].asJsonArray[0].asJsonObject.remove("quantity_in_transit")
        assertTrue(runCatching { gson.fromJson(json, TransferDetail::class.java) }.isFailure)
    }
    @Test fun receiptCannotRewriteFrozenHeaderOrDispatchActorAndTime() {
        val c = command("dispatch"); val receipt = dispatched(c)
        receipt.validate(c, detail, account)
        val mutations = listOf(receipt.transfer.copy(created_by = id()), receipt.transfer.copy(created_at = "2026-09-27T12:00:00Z"),
            receipt.transfer.copy(notes = "rewritten"), receipt.transfer.copy(dispatched_by = id()),
            receipt.transfer.copy(dispatched_at = "2026-09-28T12:00:01Z"), receipt.transfer.copy(completed_by = actor, completed_at = time))
        mutations.forEach { header -> assertTrue(runCatching { receipt.copy(transfer = header).validate(c, detail, account) }.isFailure) }
    }
    @Test fun cancellationMustBindCompletionActorAndTimestamp() {
        val c = command("cancel")
        val receipt = TransferReceipt(c.operation_id, c.action, transfer, actor, time, c.reason,
            header.copy(revision = 2, status = "cancelled", completed_by = actor, completed_at = time), listOf(line), emptyList())
        receipt.validate(c, detail, account)
        listOf(receipt.transfer.copy(completed_by = id()), receipt.transfer.copy(completed_at = "2026-09-28T12:00:01Z"),
            receipt.transfer.copy(completed_by = null, completed_at = null)).forEach {
            assertTrue(runCatching { receipt.copy(transfer = it).validate(c, detail, account) }.isFailure)
        }
    }
    @Test fun detailRejectsForeignAndFutureLastReceipt() {
        val receipt = dispatched(command("dispatch"))
        val current = TransferDetail(receipt.transfer, receipt.lines, listOf(TransferEquipment(eq, receipt.changes.single().after)), receipt)
        fun rejected(changed: TransferReceipt): Boolean = runCatching { gson.fromJson(gson.toJson(current.copy(last_receipt = changed)), TransferDetail::class.java) }.isFailure
        assertEquals(current, gson.fromJson(gson.toJson(current), TransferDetail::class.java))
        val other = id()
        assertTrue(rejected(receipt.copy(transfer_id = other, transfer = receipt.transfer.copy(id = other))))
        assertTrue(rejected(receipt.copy(transfer = receipt.transfer.copy(tenant_id = id()))))
        assertTrue(rejected(receipt.copy(transfer = receipt.transfer.copy(revision = current.transfer.revision + 1))))
    }
    @Test fun headerStatusMustAgreeWithTransitCounters() {
        val receipt = dispatched(command("dispatch"))
        val transit = TransferDetail(receipt.transfer, receipt.lines, listOf(TransferEquipment(eq, receipt.changes.single().after)), null)
        val bad = listOf(detail.copy(transfer = header.copy(status = "in_transit", dispatched_by = actor, dispatched_at = time)),
            transit.copy(transfer = transit.transfer.copy(status = "completed", completed_by = actor, completed_at = time)),
            transit.copy(transfer = header),
            transit.copy(transfer = header.copy(status = "cancelled", completed_by = actor, completed_at = time)))
        bad.forEach { assertTrue(runCatching { gson.fromJson(gson.toJson(it), TransferDetail::class.java) }.isFailure) }
    }
    @Test fun dispatchAndPartialDamagedReceiptProveTransitAndBothBins() {
        val dispatch = command("dispatch"); val sent = dispatched(dispatch); sent.validate(dispatch, detail, account)
        val before = TransferDetail(sent.transfer, sent.lines, listOf(TransferEquipment(eq, sent.changes.single().after)), sent)
        val receive = command("receive", 2, listOf(TransferItem(lineId, 1, 1)), 5)
        val after = before.equipment.single().stock.copy(stock_revision = 6, quantity_available = 7, quantity_blocked = 1, quantity_in_transit = 2,
            locations = listOf(LocationBalance(from, 6, 0), LocationBalance(to, 1, 1)))
        val receipt = TransferReceipt(receive.operation_id, receive.action, transfer, actor, time, receive.reason, sent.transfer.copy(revision = 3),
            listOf(sent.lines.single().copy(received_available = 1, received_blocked = 1, quantity_in_transit = 2)), listOf(CountChange(eq, before.equipment.single().stock, after)))
        receipt.validate(receive, before, account)
        assertTrue(runCatching { receipt.copy(changes = listOf(CountChange(eq, before.equipment.single().stock, after.copy(quantity_in_transit = 0)))).validate(receive, before, account) }.isFailure)
        assertTrue(runCatching { receipt.validate(receive.copy(items = listOf(TransferItem(lineId, 2, 0))), before, account) }.isFailure)
    }
    @Test fun returnToSourceAndLossHaveDistinctPhysicalEffects() {
        val sent = dispatched(command("dispatch")); val b = sent.changes.single().after
        val before = TransferDetail(sent.transfer, sent.lines, listOf(TransferEquipment(eq, b)), sent)
        for (action in listOf("return_to_source", "resolve_loss")) {
            val c = command(action, 2, listOf(if (action == "resolve_loss") TransferItem(lineId, quantity = 4) else TransferItem(lineId, 4, 0)), 5)
            val after = if (action == "resolve_loss") b.copy(stock_revision = 6, quantity_total = 6, quantity_in_transit = 0) else stock.copy(stock_revision = 6)
            val changed = if (action == "resolve_loss") sent.lines.single().copy(quantity_lost = 4, quantity_in_transit = 0) else sent.lines.single().copy(returned_available = 4, quantity_in_transit = 0)
            TransferReceipt(c.operation_id, action, transfer, actor, time, c.reason, sent.transfer.copy(revision = 3, status = "completed", completed_by = actor, completed_at = time), listOf(changed), listOf(CountChange(eq, b, after))).validate(c, before, account)
        }
    }
    @Test fun lostResponseRestoresImmutableCommandAcrossProcessDeath() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } throws IOException("lost")
        assertTrue(runCatching { repo.command("dispatch", emptyList(), "send") }.isFailure)
        val frozen = journal.read()!!.command!!; assertTrue(journal.read()!!.attempted)
        coEvery { api.command(any(), any(), any(), any()) } answers {
            assertEquals(frozen, secondArg<TransferCommand>())
            val receipt = dispatched(frozen); server = TransferDetail(receipt.transfer, receipt.lines, listOf(TransferEquipment(eq, receipt.changes.single().after)), receipt)
            Response.success(ApiResponse(receipt, null))
        }
        val restarted = StockTransferRepository(api, locations, rfid, journal)
        assertFalse(restarted.retry().pending)
        coVerify(exactly = 2) { api.command(transfer, frozen, account, any()) }
    }
    @Test fun receiptSurvivesRefreshFailureWithoutAnotherPost() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } answers {
            val receipt = dispatched(secondArg()); server = TransferDetail(receipt.transfer, receipt.lines, listOf(TransferEquipment(eq, receipt.changes.single().after)), receipt)
            coEvery { api.detail(any(), any(), any()) } throws IOException("refresh")
            Response.success(ApiResponse(receipt, null))
        }
        assertTrue(runCatching { repo.command("dispatch", emptyList(), "send") }.isFailure)
        assertNotNull(journal.read()!!.receipt)
        coEvery { api.detail(any(), any(), any()) } answers { Response.success(ApiResponse(server, null)) }
        repo.retry(); coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
    }
    @Test fun accountChangeAndSecondPayloadCannotReplacePending() = runTest {
        coEvery { api.command(any(), any(), any(), any()) } throws IOException("unknown")
        runCatching { repo.command("dispatch", emptyList(), "send") }
        val frozen = durable
        assertTrue(runCatching { repo.command("cancel", emptyList(), "different") }.isFailure); assertEquals(frozen, durable)
        coEvery { locations.owner() } returns owner.copy(server = "https://other.invalid")
        assertTrue(runCatching { repo.retry() }.isFailure)
        coVerify(exactly = 1) { api.command(any(), any(), any(), any()) }
    }
    @Test fun historicalTransitAbsentIsZeroButNewTransitConservesTotals() {
        val old = gson.toJsonTree(stock).asJsonObject; old.remove("quantity_in_transit")
        assertEquals(0L, gson.fromJson(old, LocationStock::class.java).quantity_in_transit)
        old.addProperty("quantity_in_transit", 1)
        assertTrue(runCatching { gson.fromJson(old, LocationStock::class.java) }.isFailure)
        assertEquals(EquipmentStatus.IN_TRANSIT, EquipmentDto(eq, status = "in_transit").toEquipment().status)
        assertEquals(EquipmentStatus.UNKNOWN, EquipmentDto(eq, status = "unexpected").toEquipment().status)
    }
    @Test fun blockedTransitCannotBeReceivedAsAvailable() = runTest {
        val sent = dispatched(command("dispatch"))
        server = TransferDetail(sent.transfer, sent.lines.map { it.copy(stock_class = "blocked") }, listOf(TransferEquipment(eq, sent.changes.single().after)), null)
        journal.save(TransferWorkspace(owner, emptyList(), server))
        assertTrue(runCatching { repo.command("receive", listOf(TransferItem(lineId, 1, 0)), "wrong condition") }.isFailure)
        coVerify(exactly = 0) { api.command(any(), any(), any(), any()) }
    }
    @Test fun countCompletionPreservesTransit() {
        val baseline = stock.copy(quantity_total = 13, quantity_in_transit = 3)
        val h = CountHeader(tenant, id(), "in_progress", 1, listOf(from), "all", 1, 1, 1, actor, time, null, null, "")
        val measured = CountLine(eq, from, 4, 10, 0, 10, 0, actor, time, "")
        val count = CountDetail(h, listOf(CountEquipment(eq, "Box", "", time, baseline)), listOf(measured), null)
        val c = CountCommand(id(), "complete", 1, reason = "count")
        val receipt = CountReceipt(c.operation_id, c.action, h.id, actor, time, c.reason, h.copy(status = "completed", revision = 2, completed_by = actor, completed_at = time), listOf(measured), listOf(CountChange(eq, baseline, baseline.copy(stock_revision = 5))))
        receipt.validate(c, count, account)
        assertTrue(runCatching { receipt.copy(changes = listOf(CountChange(eq, baseline, baseline.copy(stock_revision = 5, quantity_in_transit = 0)))).validate(c, count, account) }.isFailure)
    }
}
