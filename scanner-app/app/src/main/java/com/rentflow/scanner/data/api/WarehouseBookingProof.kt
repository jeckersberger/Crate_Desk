package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.security.MessageDigest
import java.time.Instant

private val warehouseGson = GsonBuilder().serializeNulls().create()
val warehouseConditions = listOf("operational", "good", "fair", "damaged", "decommissioned")
fun WarehouseCommand.validate() {
    requireUuid(operation_id); location_id?.let(::requireUuid)
    require(action in listOf("receive_stock", "block_stock") && expected_revision in 0 until Long.MAX_VALUE)
    require(quantity in 1..Int.MAX_VALUE.toLong()) { text(R.string.enter_quantity_between_1_2147483647) }
    require(condition in warehouseConditions && (action != "block_stock" || condition in listOf("damaged", "decommissioned")))
    require(reason.isNotBlank() && reason.toByteArray(Charsets.UTF_8).size <= 2000) { text(R.string.enter_reason_no_more_than_2000) }
    require(reference.toByteArray(Charsets.UTF_8).size <= 200) { text(R.string.reference_no_more_than_200_bytes) }
}
fun WarehouseCommand.stockClass() = if (condition in listOf("operational", "good", "fair")) "available" else "blocked"
fun warehousePreview(before: LocationStock, command: WarehouseCommand): LocationStock {
    command.validate()
    require(before.is_active && !before.reconciliation_required) { text(R.string.item_inactive_or_its_stock_needs) }
    require(before.stock_revision == command.expected_revision)
    val incoming = command.action == "receive_stock"
    val available = command.stockClass() == "available"
    require(!incoming || !available || before.condition in listOf("operational", "good", "fair")) { text(R.string.condition_item_does_not_allow_receiving) }
    require(!incoming || !available || before.status !in listOf("in_maintenance", "retired")) { text(R.string.item_in_maintenance_or_retired_it) }
    require(incoming || before.quantity(command.location_id, "available") >= command.quantity) { text(R.string.not_enough_available_stock_at_chosen) }
    val deltaAvailable = if (!incoming) -command.quantity else if (available) command.quantity else 0L
    val deltaBlocked = if (!incoming || !available) command.quantity else 0L
    val locations = before.locations.associateBy { it.location_id }.toMutableMap()
    command.location_id?.let { id ->
        val row = locations[id] ?: LocationBalance(id, 0, 0)
        locations[id] = row.copy(quantity_available = Math.addExact(row.quantity_available, deltaAvailable), quantity_blocked = Math.addExact(row.quantity_blocked, deltaBlocked))
    }
    val after = before.copy(stock_revision = before.stock_revision + 1,
        quantity_total = Math.addExact(before.quantity_total, if (incoming) command.quantity else 0),
        quantity_available = Math.addExact(before.quantity_available, deltaAvailable), quantity_blocked = Math.addExact(before.quantity_blocked, deltaBlocked),
        unassigned_available = Math.addExact(before.unassigned_available, if (command.location_id == null) deltaAvailable else 0),
        unassigned_blocked = Math.addExact(before.unassigned_blocked, if (command.location_id == null) deltaBlocked else 0),
        locations = locations.values.sortedBy { it.location_id })
    require(after.quantity_total <= Int.MAX_VALUE) { text(R.string.total_stock_exceeds_allowed_quantity) }
    return after.copy(status = physicalStatus(before, after))
}
private fun LocationStock.normalized() = copy(locations = locations.filter { it.quantity_available != 0L || it.quantity_blocked != 0L }.sortedBy { it.location_id })
fun WarehouseReceipt.validate(owner: QueueOwner, equipmentId: String, command: WarehouseCommand? = null, selected: LocationStock? = null) {
    listOf(operation_id, tenant_id, equipment_id, actor_id).forEach(::requireUuid); Instant.parse(accepted_at)
    require(tenant_id == owner.tenantId && equipment_id == equipmentId && before.equipment_id == equipmentId && after.equipment_id == equipmentId)
    val c = WarehouseCommand(operation_id, action, before.stock_revision, location_id, quantity, condition, reason, reference)
    c.validate(); require(stock_class == c.stockClass())
    if (command != null) require(c == command && actor_id == owner.userId)
    if (selected != null) require(before.normalized().samePhysical(selected.normalized())) { text(R.string.stock_in_receipt_does_not_match) }
    val expected = warehousePreview(before, c)
    require(after.prepared_remaining == before.prepared_remaining)
    require(after.normalized().samePhysical(expected.normalized())) { text(R.string.stock_change_does_not_match_request) }
    val hash = MessageDigest.getInstance("SHA-256").digest(manifest_json.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    val payload = warehouseGson.toJsonTree(this).asJsonObject.apply { remove("sha256"); remove("manifest_json") }
    require(sha256.matches(Regex("[0-9a-f]{64}")) && hash == sha256 && manifestCovers(JsonParser.parseString(manifest_json), payload)) { text(R.string.stock_receipt_has_no_matching_checksum) }
}
fun WarehouseResolution.validate(c: WarehouseCommand, selected: LocationStock, owner: QueueOwner) {
    require(operation_id == c.operation_id && equipment_id == selected.equipment_id && tenant_id == owner.tenantId && actor_id == owner.userId && action == c.action)
    require(command == warehouseGson.toJsonTree(c)) { text(R.string.resolution_belongs_different_request) }
    Instant.parse(resolved_at)
    require(outcome in listOf("accepted", "cancelled") && (receipt != null) == (outcome == "accepted"))
    receipt?.validate(owner, selected.equipment_id, c, selected)
}
