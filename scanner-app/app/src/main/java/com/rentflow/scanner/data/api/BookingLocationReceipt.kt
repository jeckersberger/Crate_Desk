package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.lang.reflect.Type
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.util.UUID

@JsonAdapter(BookingReceiptAdapter::class)
data class BookingReceipt(val id: String, val tenant_id: String, val user_id: String,
    val equipment_id: String, val action: String, val quantity: Int,
    val from_location_id: String?, val to_location_id: String?, val stock_revision: Long)

class BookingReceiptAdapter : JsonDeserializer<BookingReceipt> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): BookingReceipt {
        val o = json.asJsonObject
        fun text(key: String): String = o[key]?.let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString } ?: error(text(R.string.receipt_field_missing, key))
        fun location(key: String): String? { val value = o[key] ?: error(text(R.string.location_field_missing, key)); return if (value.isJsonNull) null else text(key).also(::requireUuid) }
        return BookingReceipt(text("id").also(::requireUuid), text("tenant_id").also(::requireUuid),
            text("user_id").also(::requireUuid), text("equipment_id").also(::requireUuid), text("action"),
            o["quantity"].asBigDecimal.intValueExact(), location("from_location_id"), location("to_location_id"),
            o["stock_revision"].asBigDecimal.longValueExact())
    }
}

internal fun serverEventId(tenant: String, event: String): String {
    val namespace = UUID.fromString("6ba7b812-9dad-11d1-80b4-00c04fd430c8")
    val bytes = MessageDigest.getInstance("SHA-1").digest(ByteBuffer.allocate(16)
        .putLong(namespace.mostSignificantBits).putLong(namespace.leastSignificantBits).array() + "$tenant:$event".toByteArray(Charsets.UTF_8)).copyOf(16)
    bytes[6] = ((bytes[6].toInt() and 0x0f) or 0x50).toByte()
    bytes[8] = ((bytes[8].toInt() and 0x3f) or 0x80).toByte()
    val buffer = ByteBuffer.wrap(bytes)
    return UUID(buffer.long, buffer.long).toString()
}

internal fun BulkScanEvent.validateLocationSelector() {
    location_id?.let(::requireUuid)
    allocation_id?.let(::requireUuid)
    require(location_id == null || !source_unassigned) { text(R.string.do_not_combine_storage_location_with) }
    require(!source_unassigned || action in listOf("checkout", "adhoc_booking")) { text(R.string.choose_source_stock_only_when_issuing) }
}

internal fun BulkSyncResponse?.acknowledges(request: List<BulkScanEvent>, owner: QueueOwner): Boolean {
    if (!acknowledges(request.size)) return false
    val explicit = request.filter { it.location_id != null || it.source_unassigned || it.server_url != null }
    if (explicit.isEmpty()) return true // Frozen older queue entries remain replayable.
    val receipts = this?.events ?: return false
    if (receipts.map { it.id }.distinct().size != receipts.size) return false
    return explicit.all { event ->
        val receipt = receipts.singleOrNull { it.id == serverEventId(owner.tenantId, event.event_id) } ?: return@all false
        receipt.tenant_id == owner.tenantId && receipt.user_id == owner.userId && receipt.equipment_id == event.equipment_id &&
            receipt.action == event.action && receipt.quantity == event.quantity && receipt.stock_revision > 0 &&
            if (event.action == "checkin") receipt.to_location_id == event.location_id && receipt.from_location_id == null
            else (if (event.location_id != null || event.source_unassigned) receipt.from_location_id == event.location_id else true) && receipt.to_location_id == null
    }
}
