package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text

fun physicalStatus(before: LocationStock, after: LocationStock): String = when {
    before.status in listOf("in_maintenance", "retired") -> before.status
    after.quantity_available > 0 || after.quantity_total == 0L -> "available"
    after.quantity_blocked == after.quantity_total -> "damaged"
    after.quantity_outstanding > 0 -> "checked_out"
    after.quantity_in_transit > 0 -> "in_transit"
    else -> "damaged"
}
fun TransferReceipt.validate(c: TransferCommand, before: TransferDetail, owner: QueueOwner) {
    require(operation_id == c.operation_id && action == c.action && reason == c.reason && actor_id == owner.userId)
    require(transfer_id == before.transfer.id && transfer.id == transfer_id && transfer.tenant_id == owner.tenantId)
    require(transfer.revision == c.expected_revision + 1 && before.transfer.revision == c.expected_revision)
    require(lines.map { it.id }.toSet() == before.lines.map { it.id }.toSet() && lines.size == before.lines.size)
    for (line in before.lines) {
        val item = c.items.find { it.line_id == line.id }
        val available = item?.quantity_available ?: 0; val blocked = item?.quantity_blocked ?: 0; val lost = item?.quantity ?: 0
        val expected = when (action) {
            "dispatch" -> line.copy(quantity_dispatched = line.quantity, quantity_in_transit = line.quantity)
            "receive" -> line.copy(received_available = line.received_available + available, received_blocked = line.received_blocked + blocked, quantity_in_transit = line.quantity_in_transit - available - blocked)
            "return_to_source" -> line.copy(returned_available = line.returned_available + available, returned_blocked = line.returned_blocked + blocked, quantity_in_transit = line.quantity_in_transit - available - blocked)
            "resolve_loss" -> line.copy(quantity_lost = line.quantity_lost + lost, quantity_in_transit = line.quantity_in_transit - lost)
            "cancel" -> line
            else -> error(text(R.string.unknown_transfer_action))
        }
        require(lines.single { it.id == line.id } == expected) { text(R.string.transfer_quantities_do_not_match_request) }
    }
    val expectedStatus = when (action) { "cancel" -> "cancelled"; "dispatch" -> "in_transit"; else -> if (lines.all { it.quantity_in_transit == 0L }) "completed" else "in_transit" }
    require(transfer.status == expectedStatus)
    require(before.transfer.status == if (action in listOf("dispatch", "cancel")) "planned" else "in_transit")
    val closing = expectedStatus in listOf("completed", "cancelled")
    if (action == "dispatch") {
        require(transfer.dispatched_by == actor_id && transfer.dispatched_at != null)
        require(java.time.Instant.parse(transfer.dispatched_at) == java.time.Instant.parse(accepted_at))
    }
    if (closing) {
        require(transfer.completed_by == actor_id && transfer.completed_at != null)
        require(java.time.Instant.parse(transfer.completed_at) == java.time.Instant.parse(accepted_at))
    }
    require(transfer == before.transfer.copy(revision = c.expected_revision + 1, status = expectedStatus,
        dispatched_by = if (action == "dispatch") actor_id else before.transfer.dispatched_by,
        dispatched_at = if (action == "dispatch") transfer.dispatched_at else before.transfer.dispatched_at,
        completed_by = if (closing) actor_id else before.transfer.completed_by,
        completed_at = if (closing) transfer.completed_at else before.transfer.completed_at)) { text(R.string.transfer_details_do_not_match_saved) }
    val affected = if (action == "dispatch") before.lines.map { it.equipment_id }.toSet()
        else before.lines.filter { l -> c.items.any { it.line_id == l.id } }.map { it.equipment_id }.toSet()
    require(changes.map { it.equipment_id }.toSet() == affected && changes.size == affected.size)
    require(c.expected_stock_revisions.map { it.equipment_id }.toSet() == affected)
    for (change in changes) {
        val original = before.equipment.single { it.equipment_id == change.equipment_id }.stock
        val a = change.after; val b = change.before
        require(b.samePhysical(original) && b.stock_revision == c.expected_stock_revisions.single { it.equipment_id == change.equipment_id }.expected_revision)
        require(a.equipment_id == b.equipment_id && a.stock_revision == b.stock_revision + 1)
        require(a.quantity_outstanding == b.quantity_outstanding && a.is_active == b.is_active && a.condition == b.condition)
        require(!a.reconciliation_required && a.status == physicalStatus(b, a))
        val deltas = mutableMapOf<Pair<String?, String>, Long>()
        var transit = 0L; var loss = 0L
        for (line in before.lines.filter { it.equipment_id == change.equipment_id }) {
            val item = c.items.find { it.line_id == line.id }
            fun add(location: String, kind: String, amount: Long) { val key = location to kind; deltas[key] = (deltas[key] ?: 0) + amount }
            when (action) {
                "dispatch" -> { add(line.from_location_id, line.stock_class, -line.quantity); transit += line.quantity }
                "receive", "return_to_source" -> if (item != null) {
                    val target = if (action == "receive") line.to_location_id else line.from_location_id
                    add(target, "available", item.quantity_available!!); add(target, "blocked", item.quantity_blocked!!)
                    transit -= item.quantity_available + item.quantity_blocked
                }
                "resolve_loss" -> if (item != null) { transit -= item.quantity!!; loss += item.quantity }
            }
        }
        require(a.quantity_in_transit == b.quantity_in_transit + transit && a.quantity_total == b.quantity_total - loss)
        val locations = (b.locations.map { it.location_id } + a.locations.map { it.location_id } + deltas.keys.map { it.first } + listOf(null)).toSet()
        for (location in locations) for (kind in listOf("available", "blocked")) require(a.quantity(location, kind) == b.quantity(location, kind) + (deltas[location to kind] ?: 0))
    }
}
