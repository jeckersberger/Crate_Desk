package com.rentflow.scanner.data.repository

import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.LocationStock
import com.rentflow.scanner.domain.model.ProjectEquipment

/** Adds bookings of this device that the server's answer does not contain yet, so that nothing is packed twice. */
internal fun List<ProjectEquipment>.withBookings(events: List<BulkScanEvent>): List<ProjectEquipment> =
    if (events.isEmpty()) this else map { row ->
        events.filter { it.equipment_id == row.equipment.id }.fold(row) { current, event ->
            when (event.action) {
                "checkout" -> event.quantity.coerceIn(0, current.unissued.coerceAtLeast(0)).let {
                    current.copy(checkedOut = current.checkedOut + it, outstanding = current.outstanding + it)
                }
                "checkin" -> event.quantity.coerceIn(0, current.outstanding).let {
                    if (event.disposition == "damaged") current.copy(returnedDamaged = current.returnedDamaged + it, outstanding = current.outstanding - it)
                    else current.copy(returned = current.returned + it, outstanding = current.outstanding - it)
                }
                else -> current
            }
        }
    }

/** The same for the stock at each location; the sums inside [LocationStock] stay consistent. */
internal fun LocationStock.withBookings(events: List<BulkScanEvent>): LocationStock =
    events.filter { it.equipment_id == equipment_id }.fold(this) { stock, event ->
        val place = event.location_id
        when (event.action) {
            "checkout" -> {
                val amount = event.quantity.toLong().coerceIn(0, stock.quantity(place, "available"))
                stock.shifted(place, -amount).copy(quantity_available = stock.quantity_available - amount,
                    quantity_outstanding = stock.quantity_outstanding + amount)
            }
            "checkin" -> {
                // Damaged stock is blocked until it has been checked, so it cannot be issued again.
                val known = place == null || stock.locations.any { it.location_id == place }
                val amount = if (event.disposition == "damaged" || !known) 0
                    else event.quantity.toLong().coerceIn(0, stock.quantity_outstanding)
                stock.shifted(place, amount).copy(quantity_available = stock.quantity_available + amount,
                    quantity_outstanding = stock.quantity_outstanding - amount)
            }
            else -> stock
        }
    }

private fun LocationStock.shifted(place: String?, amount: Long): LocationStock =
    if (place == null) copy(unassigned_available = unassigned_available + amount)
    else copy(locations = locations.map { if (it.location_id == place) it.copy(quantity_available = it.quantity_available + amount) else it })
