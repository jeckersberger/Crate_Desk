package com.rentflow.scanner.data.api

import com.google.gson.*
import java.lang.reflect.Type

class CaseDetailAdapter : JsonDeserializer<CaseDispatch> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): CaseDispatch {
        val o = json.asJsonObject
        require(o.has("check") && o["container_returned"].asJsonPrimitive.isBoolean)
        val lines = o.getAsJsonArray("lines").map { value ->
            val l = value.asJsonObject
            CaseDispatchLine(l.caseText("equipment_id"), l.caseText("allocation_id"), l.caseNumber("quantity"), l.caseNullable("from_location_id"),
                l.caseNumber("checked_out"), l.caseNumber("returned"), l.caseNumber("returned_damaged"), l.caseNumber("outstanding"))
        }
        val policy = o.getAsJsonObject("policy")
        val p = CasePolicy(policy.caseText("case_id"), policy.caseText("tenant_id"), policy.caseNumber("revision"), policy.caseText("case_type"),
            policy.getAsJsonArray("items").map { CasePolicyItem(it.asJsonObject.caseText("equipment_id"), it.asJsonObject.caseText("requirement_level")) })
        return CaseDispatch(o.caseText("id"), o.caseText("tenant_id"), o.caseText("case_id"), o.caseText("project_id"), o.caseText("actor_id"),
            o.caseNumber("revision"), o.caseText("status"), o["container_returned"].asBoolean, o.caseText("created_at"), o.caseText("updated_at"), o.caseText("notes"),
            context.deserialize(o["snapshot"], FlightcaseSnapshot::class.java), p, lines,
            if (o["check"].isJsonNull) null else context.deserialize(o["check"], CaseCheckReport::class.java))
    }
}
