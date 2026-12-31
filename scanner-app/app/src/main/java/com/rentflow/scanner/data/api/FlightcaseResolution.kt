package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.lang.reflect.Type
import java.time.Instant

data class FlightcaseResolve(val case_id: String, val action: String, val command: FlightcaseCheck)
@JsonAdapter(FlightcaseResolutionAdapter::class)
data class FlightcaseResolution(val operation_id: String, val case_id: String, val tenant_id: String,
    val actor_id: String, val action: String, val outcome: String, val resolved_at: String,
    val command: JsonObject, val receipt: FlightcaseReport?)
class FlightcaseResolutionAdapter : JsonDeserializer<FlightcaseResolution> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): FlightcaseResolution {
        val o = json.asJsonObject
        listOf("operation_id", "case_id", "tenant_id", "actor_id", "action", "outcome", "resolved_at", "command", "receipt").forEach { require(o.has(it)) }
        return FlightcaseResolution(o["operation_id"].asString, o["case_id"].asString, o["tenant_id"].asString, o["actor_id"].asString,
            o["action"].asString, o["outcome"].asString, o["resolved_at"].asString, o["command"].asJsonObject,
            if (o["receipt"].isJsonNull) null else context.deserialize(o["receipt"], FlightcaseReport::class.java))
    }
}
fun FlightcaseResolution.validate(original: FlightcaseCheck, snapshot: FlightcaseSnapshot, owner: QueueOwner) {
    require(operation_id == original.operation_id && case_id == snapshot.`case`.id && action == "check")
    require(tenant_id == owner.tenantId && actor_id == owner.userId)
    require(command == GsonBuilder().serializeNulls().create().toJsonTree(original)) { text(R.string.resolution_contains_different_check_request) }
    require(outcome in listOf("accepted", "cancelled") && (outcome == "accepted") == (receipt != null))
    Instant.parse(resolved_at)
    receipt?.validate(original, snapshot, owner)
}
