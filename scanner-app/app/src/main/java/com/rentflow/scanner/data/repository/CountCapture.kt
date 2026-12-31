package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.i18n.text
import java.time.Instant

data class CountDraft(val available: String = "", val blocked: String = "", val operationId: String? = null)
data class CountObservation(val epc: String, val locationId: String?, val stockClass: String,
    val equipmentId: String?, val status: String, val seenAt: String, val message: String = "", val exclusionReason: String? = null, val round: Int = 0, val baseStatus: String? = null) {
    val key get() = "${epc}:${locationId ?: "unassigned"}:${stockClass}:${round}"
}
data class CountCapture(val selectedKey: String? = null, val drafts: Map<String, CountDraft> = emptyMap(),
    val locationChosen: Boolean = false, val locationId: String? = null, val stockClass: String? = null,
    val observations: List<CountObservation> = emptyList())
val CountWorkspace.captureState get() = capture ?: CountCapture()

fun CountWorkspace.withDraft(key: String, available: String? = null, blocked: String? = null): CountWorkspace {
    val line = projectedLines().single { it.key == key }
    val field = captureState
    val old = field.drafts[key] ?: CountDraft(line.measured_available?.toString().orEmpty(), line.measured_blocked?.toString().orEmpty())
    return copy(capture = field.copy(selectedKey = key, drafts = field.drafts + (key to old.copy(
        available = available ?: old.available, blocked = blocked ?: old.blocked, operationId = null))))
}
fun CountWorkspace.observe(epc: String): CountWorkspace {
    val field = captureState
    require(field.locationChosen && field.locationId in detail.check.location_ids && field.stockClass in listOf("available", "blocked")) { text(R.string.choose_location_stock_type_before_reading) }
    val normalized = canonicalEpc(epc)
    val prior = field.observations.filter { it.epc == normalized && it.locationId == field.locationId && it.stockClass == field.stockClass }
    if (prior.any { it.status != "excluded" }) return this
    require(field.observations.size < 5000) { text(R.string.no_more_than_5000_codes_stop) }
    val matches = detail.equipment.filter { it.rfid?.rfid_tag == normalized }
    val observation = CountObservation(normalized, field.locationId, field.stockClass!!, matches.singleOrNull()?.equipment_id,
        when (matches.size) { 0 -> "unresolved"; 1 -> "identified"; else -> "ambiguous" }, Instant.now().toString(),
        when (matches.size) { 0 -> text(R.string.unknown_at_start_count_check_online); 1 -> text(R.string.item_recognised_enter_quantity); else -> text(R.string.several_matches_choose_by_hand) }, round = prior.size)
    return copy(capture = field.copy(observations = conflicts(field.observations + observation)))
}
fun conflicts(observations: List<CountObservation>): List<CountObservation> {
    val conflicting = observations.filter { it.status != "excluded" }.groupBy { it.epc }.filterValues { it.size > 1 }.keys
    return observations.map { row ->
        when {
            row.status == "excluded" -> row
            row.epc in conflicting -> row.copy(status = "conflict", baseStatus = row.baseStatus ?: row.status, message = text(R.string.rfid_tag_assigned_several_locations_clarify))
            row.status == "conflict" -> row.copy(status = row.baseStatus ?: "unresolved", message = text(R.string.check_remaining_scan_count_pieces_by))
            else -> row
        }
    }
}
