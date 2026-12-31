package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.time.Instant
import java.util.UUID

private val flightcaseGson = GsonBuilder().serializeNulls().create()
/**
 * Everything this app read from a receipt must stand in the hashed manifest with the same value. Fields a
 * newer server adds are allowed; otherwise a booking the server has accepted would look failed here.
 */
internal fun manifestCovers(manifest: JsonElement?, known: JsonElement): Boolean = when {
    known.isJsonObject -> manifest != null && manifest.isJsonObject &&
        known.asJsonObject.entrySet().all { (key, value) -> manifestCovers(manifest.asJsonObject[key], value) }
    known.isJsonArray -> manifest != null && manifest.isJsonArray && manifest.asJsonArray.size() == known.asJsonArray.size() &&
        known.asJsonArray.zip(manifest.asJsonArray).all { (value, original) -> manifestCovers(original, value) }
    else -> manifest == known
}
private fun verifyManifest(manifest: String, hash: String, expected: JsonObject) {
    require(hash.matches(Regex("[0-9a-f]{64}")))
    val calculated = MessageDigest.getInstance("SHA-256").digest(manifest.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    require(hash == calculated && manifestCovers(JsonParser.parseString(manifest), expected)) { text(R.string.check_receipt_does_not_match_its) }
}
fun FlightcaseHeader.validate(tenant: String) {
    requireUuid(id); require(tenant_id == tenant && revision >= 0)
    require(name.isNotBlank() && name.toByteArray().size <= 255 && barcode.isNotBlank() && barcode.toByteArray().size <= 255)
    Instant.parse(created_at); Instant.parse(updated_at)
}
fun FlightcaseSnapshot.validate(tenant: String) {
    `case`.validate(tenant)
    require(items.size <= 500 && items.map { it.equipment_id }.distinct().size == items.size)
    items.forEach { requireUuid(it.equipment_id); require(it.quantity in 1..1_000_000 && it.rfid.equipment_id == it.equipment_id && it.rfid.rfid_revision >= 0) }
    verifyManifest(manifest_json, sha256, JsonObject().apply {
        add("case", flightcaseGson.toJsonTree(`case`)); add("items", flightcaseGson.toJsonTree(items))
    })
}
fun flightcaseReportId(tenant: String, operation: String): String {
    val ns = UUID.fromString(tenant)
    val hash = MessageDigest.getInstance("SHA-1").digest(ByteBuffer.allocate(16).putLong(ns.mostSignificantBits).putLong(ns.leastSignificantBits).array() + "flightcase-check:$operation".toByteArray())
    hash[6] = ((hash[6].toInt() and 15) or 80).toByte(); hash[8] = ((hash[8].toInt() and 63) or 128).toByte()
    val b = ByteBuffer.wrap(hash); return UUID(b.long, b.long).toString()
}
fun FlightcaseReport.validate(tenant: String, caseId: String) {
    requireUuid(operation_id); requireUuid(actor_id); require(id == flightcaseReportId(tenant, operation_id))
    require(tenant_id == tenant && case_id == caseId && snapshot.`case`.id == caseId)
    snapshot.validate(tenant); Instant.parse(accepted_at)
    val payload = flightcaseGson.toJsonTree(this).asJsonObject.apply { remove("sha256"); remove("manifest_json") }
    verifyManifest(manifest_json, sha256, payload)
    require(lines.size <= 500 && observations.size <= 1000 && lines.map { it.equipment_id }.distinct().size == lines.size)
    require(lines.map { it.equipment_id }.containsAll(snapshot.items.map { it.equipment_id }))
    lines.forEach { line ->
        requireUuid(line.equipment_id); require(line.rfid.equipment_id == line.equipment_id)
        val original = snapshot.items.find { it.equipment_id == line.equipment_id }
        require(line.expected_quantity == (original?.quantity ?: 0L))
        if (original != null) require(line.name == original.name && line.barcode == original.barcode && line.rfid == original.rfid)
        require(line.actual_quantity == null || line.actual_quantity in 0..1_000_000)
        require(line.missing_quantity == (line.actual_quantity?.let { maxOf(0L, line.expected_quantity - it) } ?: 0L))
        require(line.extra_quantity == (line.actual_quantity?.let { maxOf(0L, it - line.expected_quantity) } ?: 0L))
    }
    observations.forEach { row ->
        require(row.kind in listOf("rfid", "barcode") && row.value.isNotBlank() && row.value.toByteArray().size <= 255)
        row.equipment_id?.let { id ->
            val line = lines.single { it.equipment_id == id }
            if (row.kind == "rfid") require(row.value == line.rfid.rfid_tag && row.rfid_revision == line.rfid.rfid_revision)
            else require(row.value == line.barcode && row.rfid_revision == null)
        }
    }
    val complete = snapshot.items.isNotEmpty() && lines.all { it.actual_quantity != null && it.missing_quantity == 0L && it.extra_quantity == 0L } && observations.all { row -> row.equipment_id != null && snapshot.items.any { it.equipment_id == row.equipment_id } }
    require(status == if (complete) "complete" else "incomplete") { text(R.string.check_status_does_not_match_quantities) }
}
fun FlightcaseReport.validate(command: FlightcaseCheck, frozen: FlightcaseSnapshot, owner: QueueOwner) {
    validate(owner.tenantId, frozen.`case`.id)
    require(operation_id == command.operation_id && actor_id == owner.userId && snapshot == frozen)
    require(command.expected_revision == frozen.`case`.revision && command.snapshot_sha256 == frozen.sha256)
    require(notes == command.notes && observations == command.observations)
    val expectedIds = (command.measurements.map { it.equipment_id } + frozen.items.map { it.equipment_id } + command.observations.mapNotNull { it.equipment_id }).toSet()
    require(lines.map { it.equipment_id }.toSet() == expectedIds)
    lines.forEach { line -> require(line.actual_quantity == command.measurements.find { it.equipment_id == line.equipment_id }?.quantity) }
}
