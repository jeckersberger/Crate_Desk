package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.time.Instant
import java.util.UUID

data class CountResolveRequest(val count_id: String?, val command: JsonObject)
@com.google.gson.annotations.JsonAdapter(CountResolutionAdapter::class)
data class CountResolution(val operation_id: String, val count_id: String, val actor_id: String, val tenant_id: String,
    val action: String, val outcome: String, val command_hash: String, val resolved_at: String,
    val command: JsonObject, val receipt: CountReceipt?)

fun createdCountId(tenant: String, operation: String): String {
    val namespace = UUID.fromString(tenant)
    val bytes = ByteBuffer.allocate(16).putLong(namespace.mostSignificantBits).putLong(namespace.leastSignificantBits).array()
    val hash = MessageDigest.getInstance("SHA-1").digest(bytes + "stock-count:$operation".toByteArray(Charsets.UTF_8))
    hash[6] = ((hash[6].toInt() and 15) or 80).toByte(); hash[8] = ((hash[8].toInt() and 63) or 128).toByte()
    val b = ByteBuffer.wrap(hash); return UUID(b.long, b.long).toString()
}
fun CountResolution.validate(request: CountResolveRequest, owner: QueueOwner) {
    require(operation_id == request.command["operation_id"].asString && actor_id == owner.userId && tenant_id == owner.tenantId)
    require(count_id == (request.count_id ?: createdCountId(owner.tenantId, operation_id)))
    require(action == if (request.count_id == null) "create" else request.command["action"].asString)
    require(command == request.command && command_hash.matches(Regex("[0-9a-f]{64}"))) { text(R.string.resolution_receipt_does_not_match_original) }
    Instant.parse(resolved_at)
    require(outcome in listOf("accepted", "cancelled") && (outcome == "accepted") == (receipt != null))
    receipt?.let { require(it.operation_id == operation_id && it.count_id == count_id && it.actor_id == actor_id && it.action == action && it.check.tenant_id == tenant_id) }
}

class CountResolutionAdapter : JsonDeserializer<CountResolution> {
    override fun deserialize(json: JsonElement, type: java.lang.reflect.Type, context: JsonDeserializationContext): CountResolution {
        val o = json.asJsonObject
        listOf("operation_id", "count_id", "actor_id", "tenant_id", "action", "outcome", "command_hash", "resolved_at", "command", "receipt").forEach { require(o.has(it)) { text(R.string.resolution_field_missing, it) } }
        fun text(key: String) = o[key].also { require(it.isJsonPrimitive && it.asJsonPrimitive.isString) }.asString
        return CountResolution(text("operation_id"), text("count_id"), text("actor_id"), text("tenant_id"), text("action"), text("outcome"), text("command_hash"), text("resolved_at"), o["command"].asJsonObject,
            if (o["receipt"].isJsonNull) null else context.deserialize(o["receipt"], CountReceipt::class.java))
    }
}
