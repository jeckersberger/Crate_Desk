package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text

fun buildCaseAction(w: CaseWorkspace, operation: String, action: String): PendingCaseAction {
    require(w.notes.toByteArray(Charsets.UTF_8).size <= 2000)
    fun plans(): List<CasePlanLine> = w.lines.filterValues { it.quantity.isNotBlank() && it.quantity != "0" }.map { (id, input) ->
        require(w.snapshot.items.any { it.equipment_id == id })
        val quantity = requireNotNull(input.quantity.toLongOrNull()) { text(R.string.enter_whole_number) }; require(quantity in 1..1_000_000)
        require(input.sourceChosen) { text(R.string.choose_source_location) }
        val allocation = requireNotNull(input.allocation) { text(R.string.choose_project_line) }
        val selection = requireNotNull(w.selections[id]) { text(R.string.load_stock) }
        require(input.source == null || selection.locations.any { it.id == input.source })
        val row = w.allocations.single { it.id == allocation }
        require(row.equipment_id == id && row.project_id == (w.dispatch?.project_id ?: w.project?.id) && row.status != "released")
        require(quantity <= requireNotNull(row.quantity).toLong() - requireNotNull(row.checked_out).toLong()) { text(R.string.open_project_quantity_not_enough) }
        CasePlanLine(id, allocation, quantity, input.source)
    }.also { require(it.isNotEmpty() && it.size <= 500) { text(R.string.choose_at_least_one_project_line) } }
    if (action == "create") {
        require(w.dispatch == null)
        return PendingCaseAction(null, create = CaseDispatchCreate(operation, w.snapshot.`case`.id, requireNotNull(w.project).id,
            w.snapshot.`case`.revision, w.policy.revision, plans(), w.notes))
    }
    val d = requireNotNull(w.dispatch); var c = CaseDispatchCommand(operation, action, d.revision)
    var stocks = emptyMap<String, LocationStock>()
    when (action) {
        "replace" -> { require(d.status == "draft"); c = c.copy(lines = plans(), notes = w.notes) }
        "prepare" -> require(d.status == "draft")
        "cancel" -> require(d.status in listOf("draft", "prepared"))
        "check" -> {
            require(d.status == "prepared" && w.observations.all { it.status in listOf("known", "unknown") }) { text(R.string.clarify_open_codes_first) }
            val measured = d.snapshot.items.map { item ->
                val input = w.measured[item.equipment_id].orEmpty().trim()
                val q = if (input.isEmpty()) null else requireNotNull(input.toLongOrNull()) { text(R.string.enter_whole_number) }.also { require(it in 0..1_000_000) }
                FlightcaseMeasured(item.equipment_id, q)
            }
            c = c.copy(measurements = measured, observations = w.observations.map { it.observation })
        }
        "checkout" -> {
            val check = requireNotNull(d.check) { text(R.string.check_contents_first) }
            require(caseCheckIsCurrent(w)) { text(R.string.confirm_changed_counts_or_codes_again) }
            require(d.status == "prepared" && check.eligible && w.acknowledgedWarnings == check.warning_ids.toSet()) { text(R.string.check_required_items_confirm_notes) }
            stocks = d.lines.associate { line ->
                val selection = requireNotNull(w.selections[line.equipment_id]) { text(R.string.load_current_stock_every_line) }
                require(selection.owner == w.owner && selection.stock.quantity(line.from_location_id, "available") >= line.quantity)
                require(selection.stock.is_active && !selection.stock.reconciliation_required)
                line.equipment_id to selection.stock
            }
            c = c.copy(check_id = check.id, check_sha256 = check.sha256, acknowledged_warning_ids = check.warning_ids,
                expected_stock_revisions = stocks.map { TransferRevision(it.key, it.value.stock_revision) })
        }
        "return" -> {
            require(d.status == "checked_out")
            val rows = w.returns.filterValues { it.quantity.isNotBlank() && it.quantity != "0" }.map { (id, input) ->
                val line = d.lines.single { it.equipment_id == id }; val q = requireNotNull(input.quantity.toLongOrNull())
                require(q in 1..line.outstanding && input.disposition in listOf("serviceable", "damaged"))
                require(input.destinationChosen) { text(R.string.choose_target_location) }
                val selection = requireNotNull(w.selections[id]); require(selection.owner == w.owner)
                require(input.destination == null || selection.locations.any { it.id == input.destination && it.is_active })
                CaseReturn(id, q, input.disposition, input.destination)
            }
            require(rows.isNotEmpty() || w.containerReturned) { text(R.string.confirm_return_quantity_or_return_case) }
            stocks = rows.associate { it.equipment_id to requireNotNull(w.selections[it.equipment_id]).stock }
            c = c.copy(returns = rows, container_returned = w.containerReturned,
                expected_stock_revisions = stocks.map { TransferRevision(it.key, it.value.stock_revision) })
        }
        else -> error(text(R.string.unknown_flightcase_action))
    }
    return PendingCaseAction(d.id, command = c, before = d, stocks = stocks)
}

fun caseCheckIsCurrent(w: CaseWorkspace): Boolean {
    val report = w.dispatch?.check ?: return false
    val measured = w.snapshot.items.map { item ->
        val raw = w.measured[item.equipment_id].orEmpty().trim()
        val quantity = if (raw.isEmpty()) null else raw.toLongOrNull() ?: return false
        FlightcaseMeasured(item.equipment_id, quantity)
    }
    return measured.toSet() == report.measurements.toSet() && w.observations.all { it.status in listOf("known", "unknown") } &&
        w.observations.map { it.observation } == report.observations
}
