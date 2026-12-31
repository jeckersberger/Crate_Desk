package com.rentflow.scanner.data.api

/** Approval proves the exact measured physical distribution, never just status. */
fun CountReceipt.validateCountCompletion(count: CountDetail) {
    require(check.status == "completed" && check.completed_by == actor_id && check.completed_at != null)
    require(lines.associateBy { it.key } == count.lines.associateBy { it.key })
    require(changes.map { it.equipment_id }.toSet() == count.equipment.map { it.equipment_id }.toSet())
    require(changes.size == count.equipment.size)
    for (change in changes) {
        val baseline = count.equipment.single { it.equipment_id == change.equipment_id }.baseline
        val before = change.before; val after = change.after
        require(before.samePhysical(baseline) && after.equipment_id == before.equipment_id)
        require(after.stock_revision == before.stock_revision + 1 && after.quantity_outstanding == before.quantity_outstanding)
        require(after.quantity_in_transit == before.quantity_in_transit)
        require(after.status == physicalStatus(before, after))
        require(after.is_active == before.is_active && after.condition == before.condition && !after.reconciliation_required)
        val measured = count.lines.filter { it.equipment_id == change.equipment_id }
        require(measured.all { it.measured_available != null && it.measured_blocked != null })
        val locations = (before.locations.map { it.location_id } + after.locations.map { it.location_id } + count.check.location_ids + listOf(null)).toSet()
        for (location in locations) {
            val line = measured.find { it.location_id == location }
            require(after.quantity(location, "available") == (line?.measured_available ?: before.quantity(location, "available")))
            require(after.quantity(location, "blocked") == (line?.measured_blocked ?: before.quantity(location, "blocked")))
        }
        require(after.quantity_total == after.quantity_available + after.quantity_blocked + after.quantity_outstanding + after.quantity_in_transit)
    }
}
