package com.rentflow.scanner.data.repository

import com.rentflow.scanner.data.api.ProjectAllocationDto

internal fun openAllocations(w: CaseWorkspace, equipment: String): List<ProjectAllocationDto> =
    w.allocations.filter { it.equipment_id == equipment && it.status != "released" && remaining(it) > 0 }

private fun remaining(row: ProjectAllocationDto) = (row.quantity ?: 0) - (row.checked_out ?: 0).toLong()

/** Artikel, deren aktueller Bestand für den nächsten Schritt gebraucht wird. */
internal fun caseStockNeeds(w: CaseWorkspace): List<String> = when (w.dispatch?.status) {
    null, "draft" -> w.snapshot.items.map { it.equipment_id }.filter { openAllocations(w, it).isNotEmpty() }
    "prepared" -> if (w.dispatch.check?.eligible == true) w.dispatch.lines.map { it.equipment_id } else emptyList()
    "checked_out" -> w.dispatch.lines.filter { it.outstanding > 0 }.map { it.equipment_id }
    else -> emptyList()
}

/** Füllt nur aus, was eindeutig ist und noch niemand eingetragen hat. */
internal fun caseDefaults(w: CaseWorkspace): CaseWorkspace = when {
    w.dispatch == null -> w.copy(lines = w.lines + w.snapshot.items.filter { it.equipment_id !in w.lines }.mapNotNull { item ->
        val row = openAllocations(w, item.equipment_id).singleOrNull() ?: return@mapNotNull null
        val stock = w.selections[item.equipment_id]?.stock ?: return@mapNotNull null
        val quantity = minOf(item.quantity, remaining(row))
        val sources = (listOf<String?>(null) + stock.locations.map { it.location_id }).filter { stock.quantity(it, "available") >= quantity }
        item.equipment_id to CaseLineInput(quantity.toString(), row.id, sources.singleOrNull(), sources.size == 1)
    })
    w.dispatch.status == "checked_out" -> w.copy(returns = w.returns + w.dispatch.lines.filter { it.outstanding > 0 }.mapNotNull { line ->
        val input = w.returns[line.equipment_id] ?: CaseReturnInput()
        val home = line.from_location_id
        val known = home == null || w.selections[line.equipment_id]?.locations?.any { it.id == home && it.is_active } == true
        if (input.destinationChosen || !known) null else line.equipment_id to input.copy(destination = home, destinationChosen = true)
    })
    else -> w
}
