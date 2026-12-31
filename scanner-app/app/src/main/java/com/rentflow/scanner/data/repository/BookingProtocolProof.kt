package com.rentflow.scanner.data.repository

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import java.security.MessageDigest
import java.time.Instant
import java.time.temporal.ChronoUnit
import java.util.Base64

fun protocolSha(bytes: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
fun signatureDigest(encoded: String): String {
    val bytes = Base64.getDecoder().decode(encoded)
    require(bytes.size in 33..512 * 1024 && bytes.take(8) == listOf(137, 80, 78, 71, 13, 10, 26, 10).map { it.toByte() }) { text(R.string.signature_must_png_no_more_than) }
    return protocolSha(bytes)
}
private fun JsonObject.text(key: String): String = requireNotNull(get(key)) { text(R.string.record_field_missing, key) }.let {
    require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString
}
private fun JsonObject.optional(key: String): String? = get(key)?.takeUnless { it.isJsonNull }?.let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString }
private fun JsonObject.number(key: String): Long = requireNotNull(get(key)).let {
    require(it.isJsonPrimitive && it.asJsonPrimitive.isNumber); it.asString.toLong()
}

fun JsonObject.verifyProtocol(protocol: BookingProtocol) {
    val request = requireNotNull(protocol.request)
    val expected = requireNotNull(protocol.events)
    val manifestText = text("manifest_json")
    check(text("sha256") == protocolSha(manifestText.toByteArray(Charsets.UTF_8))) { text(R.string.checksum_record_wrong) }
    val manifest = JsonParser.parseString(manifestText).asJsonObject
    val keys = setOf("session", "events", "finalized_at", "signature_sha256")
    check(manifest.keySet() == keys && keys.all { manifest[it] == get(it) }) { text(R.string.content_record_differs_from_confirmed_version) }
    val finalized = Instant.parse(text("finalized_at"))
    val signature = request.signature_data?.let(::signatureDigest)
    require(has("signature_sha256"))
    check(optional("signature_sha256") == signature) { text(R.string.signature_not_confirmed_unchanged) }
    val session = getAsJsonObject("session")
    check(session.text("id") == protocol.remoteSession && session.text("tenant_id") == protocol.owner.account.tenantId &&
        session.text("started_by") == protocol.owner.account.userId && session.text("session_type") == protocol.kind &&
        session.text("project_id") == request.project_id && session.text("status") == "completed" &&
        session.number("items_count") == expected.sumOf { it.quantity.toLong() } &&
        session.optional("signature_data").orEmpty() == request.signature_data.orEmpty()) { text(R.string.record_session_does_not_belong_saved) }
    val ended = Instant.parse(session.text("ended_at"))
    check(!ended.isAfter(finalized) && !Instant.parse(session.text("started_at")).isAfter(ended))
    Instant.parse(session.text("created_at"))
    val events = getAsJsonArray("events")
    check(events.size() == expected.size && events.map { it.asJsonObject.text("id") } == request.event_ids) { text(R.string.record_contains_other_bookings) }
    events.zip(expected).forEach { (value, event) ->
        val actual = value.asJsonObject
        check(actual.text("id") == persistedScanEventId(protocol.owner.account.tenantId, event.event_id) &&
            actual.text("tenant_id") == protocol.owner.account.tenantId && actual.text("user_id") == protocol.owner.account.userId &&
            actual.text("action") == event.action && actual.text("device_id") == event.device_id && actual.optional("barcode").orEmpty() == event.barcode &&
            actual.text("equipment_id") == event.equipment_id && actual.text("project_id") == event.project_id &&
            actual.number("quantity") == event.quantity.toLong() && actual.number("stock_revision") > 0 &&
            actual.optional("disposition").orEmpty() == event.disposition && actual.optional("allocation_id") == event.allocation_id &&
            actual.optional("location_id") == event.location_id && actual.optional("session_id") == null &&
            actual.optional("condition_notes").orEmpty() == event.condition_notes.orEmpty() &&
            actual.get("condition_rating")?.takeUnless { it.isJsonNull }?.asString?.toInt() == event.condition_rating &&
            Instant.parse(actual.text("timestamp")) == Instant.parse(event.timestamp).truncatedTo(ChronoUnit.MICROS)) { text(R.string.booking_receipt_in_record_wrong) }
        require(actual.has("from_location_id") && actual.has("to_location_id"))
        val unassigned = actual.get("source_unassigned")?.let { require(it.isJsonPrimitive && it.asJsonPrimitive.isBoolean); it.asBoolean } ?: false
        check(unassigned == event.source_unassigned)
        if (event.action == "checkin") check(actual.optional("to_location_id") == event.location_id && actual.optional("from_location_id") == null)
        else {
            check(actual.optional("to_location_id") == null)
            if (event.location_id != null || event.source_unassigned) check(actual.optional("from_location_id") == event.location_id)
        }
    }
    check(getAsJsonArray("photos").size() == 0) { text(R.string.final_receipt_must_not_contain_changeable) }
}
