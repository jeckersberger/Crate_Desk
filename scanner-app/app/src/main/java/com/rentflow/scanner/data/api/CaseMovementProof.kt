package com.rentflow.scanner.data.api

import com.google.gson.JsonObject
import com.rentflow.scanner.data.repository.PendingCaseAction
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.util.UUID

internal fun caseUuid(namespace: String, name: String): String {
    val n = UUID.fromString(namespace)
    val bytes = MessageDigest.getInstance("SHA-1").digest(ByteBuffer.allocate(16).putLong(n.mostSignificantBits).putLong(n.leastSignificantBits).array() + name.toByteArray(Charsets.UTF_8)).copyOf(16)
    bytes[6] = ((bytes[6].toInt() and 15) or 80).toByte(); bytes[8] = ((bytes[8].toInt() and 63) or 128).toByte()
    val b = ByteBuffer.wrap(bytes); return UUID(b.long, b.long).toString()
}
internal fun JsonObject.caseText(key: String): String = requireNotNull(get(key)).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString }
internal fun JsonObject.caseNumber(key: String): Long = requireNotNull(get(key)).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isNumber); it.asBigDecimal.longValueExact() }
internal fun JsonObject.caseNullable(key: String): String? = requireNotNull(get(key)).let { if (it.isJsonNull) null else caseText(key) }
internal fun validateCaseMovements(pending: PendingCaseAction, receipt: CaseDispatchReceipt) {
    val before = requireNotNull(pending.before); val c = requireNotNull(pending.command); val after = requireNotNull(receipt.dispatch)
    val checkout = c.action == "checkout"
    require(after.lines.map { it.plan() }.toSet() == before.lines.map { it.plan() }.toSet())
    if (checkout) {
        val check = requireNotNull(before.check)
        require(before.status == "prepared" && after.status == "checked_out" && check.eligible)
        require(c.check_id == check.id && c.check_sha256 == check.sha256 && c.acknowledged_warning_ids.toSet() == check.warning_ids.toSet())
        require(!after.container_returned)
    } else {
        require(before.status == "checked_out" && after.container_returned == (before.container_returned || c.container_returned))
        require(after.status == if (after.container_returned && after.lines.all { it.outstanding == 0L }) "returned" else "checked_out")
    }
    require(after.check == before.check)
    val affected = if (checkout) before.lines.map { it.equipment_id }.toSet() else c.returns.map { it.equipment_id }.toSet()
    require(receipt.movements.size == affected.size && receipt.movements.map { it.equipment_id }.toSet() == affected)
    require(c.expected_stock_revisions.size == affected.size && c.expected_stock_revisions.map { it.equipment_id }.toSet() == affected)
    before.lines.forEach { line ->
        val returning = c.returns.singleOrNull { it.equipment_id == line.equipment_id }
        val expected = if (checkout) line.copy(checked_out = line.quantity, outstanding = line.quantity)
        else if (returning == null) line else line.copy(outstanding = line.outstanding - returning.quantity,
            returned = line.returned + if (returning.disposition == "serviceable") returning.quantity else 0,
            returned_damaged = line.returned_damaged + if (returning.disposition == "damaged") returning.quantity else 0)
        require(after.lines.single { it.equipment_id == line.equipment_id } == expected)
    }
    receipt.movements.forEach { m ->
        val line = before.lines.single { it.equipment_id == m.equipment_id }
        val returning = c.returns.singleOrNull { it.equipment_id == m.equipment_id }
        val quantity = if (checkout) line.quantity else requireNotNull(returning).quantity
        val disposition = if (checkout) "" else requireNotNull(returning).disposition
        require(m.quantity == quantity && m.disposition == disposition)
        val b = m.before; val a = m.after; val captured = requireNotNull(pending.stocks[m.equipment_id])
        require(b.samePhysical(captured) && b.equipment_id == m.equipment_id && b.stock_revision == c.expected_stock_revisions.single { it.equipment_id == m.equipment_id }.expected_revision)
        require(a.equipment_id == b.equipment_id && a.stock_revision == b.stock_revision + 1 && a.quantity_total == b.quantity_total)
        require(a.quantity_in_transit == b.quantity_in_transit && a.quantity_outstanding == b.quantity_outstanding + if (checkout) quantity else -quantity)
        require(a.condition == b.condition && a.is_active == b.is_active && !a.reconciliation_required && a.status == physicalStatus(b, a))
        val location = if (checkout) line.from_location_id else returning!!.to_location_id
        val kind = if (checkout || disposition == "serviceable") "available" else "blocked"
        val locations = (b.locations.map { it.location_id } + a.locations.map { it.location_id } + listOf(location, null)).toSet()
        for (loc in locations) for (stockClass in listOf("available", "blocked")) {
            val delta = if (loc == location && stockClass == kind) if (checkout) -quantity else quantity else 0L
            require(a.quantity(loc, stockClass) == b.quantity(loc, stockClass) + delta)
        }
        val r = m.result
        require(r.caseText("operation_id") == caseUuid(c.operation_id, "case-movement:${m.equipment_id}"))
        require(r.caseText("action") == if (checkout) "checkout" else "checkin")
        require(r.caseNumber("stock_revision") == a.stock_revision && r.caseNumber("quantity_available") == a.quantity_available && r.caseNumber("quantity_blocked") == a.quantity_blocked)
        require(r.caseNullable("from_location_id") == if (checkout) location else null)
        require(r.caseNullable("to_location_id") == if (checkout) null else location)
        require(java.time.Instant.parse(r.caseText("accepted_at")) == java.time.Instant.parse(receipt.accepted_at))
        val allocation = r.getAsJsonObject("allocation")
        require(allocation.caseText("id") == line.allocation_id && allocation.caseText("equipment_id") == line.equipment_id && allocation.caseText("project_id") == before.project_id)
        require(allocation.caseNumber("checked_out") >= after.lines.single { it.equipment_id == line.equipment_id }.checked_out)
        require(allocation.caseNumber("returned") + allocation.caseNumber("returned_damaged") + allocation.caseNumber("outstanding") == allocation.caseNumber("checked_out"))
    }
}
fun CaseMovementAck.validate(pending: PendingCaseAction, owner: com.rentflow.scanner.data.preferences.QueueOwner) {
    receipt.validate(owner, pending)
    require(events.size == receipt.movements.size && events.map { it.caseText("id") }.distinct().size == events.size)
    val dispatch = requireNotNull(receipt.dispatch)
    receipt.movements.forEach { m ->
        val event = events.single { it.caseText("id") == m.result.caseText("operation_id") }
        require(event.caseText("tenant_id") == owner.tenantId && event.caseText("user_id") == owner.userId && event.caseText("equipment_id") == m.equipment_id)
        require(event.caseText("project_id") == dispatch.project_id && event.caseText("action") == m.result.caseText("action") && event.caseNumber("quantity") == m.quantity)
        require(event.caseNumber("stock_revision") == m.after.stock_revision && event.caseNullable("from_location_id") == m.result.caseNullable("from_location_id") && event.caseNullable("to_location_id") == m.result.caseNullable("to_location_id"))
        require(event.caseText("allocation_id") == m.result.getAsJsonObject("allocation").caseText("id"))
        require((event["disposition"]?.asString ?: "") == m.disposition)
        require(java.time.Instant.parse(event.caseText("timestamp")) == java.time.Instant.parse(receipt.accepted_at))
        require((event["source_unassigned"]?.asBoolean ?: false) == (receipt.action == "checkout" && m.result.caseNullable("from_location_id") == null))
        val ref = event.getAsJsonObject("case_reference")
        require(ref["check_id"]?.takeUnless { it.isJsonNull }?.asString == dispatch.check?.id)
        require((ref["check_sha256"]?.asString ?: "") == (dispatch.check?.sha256 ?: ""))
        require(ref.caseText("dispatch_id") == dispatch.id && ref.caseText("case_id") == dispatch.case_id && ref.caseText("operation_id") == receipt.operation_id && ref.caseText("receipt_sha256") == receipt.sha256 && ref.caseNumber("policy_revision") == dispatch.policy.revision)
    }
}
