package com.rentflow.scanner.data.repository

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.rentflow.scanner.data.api.*
import java.time.Instant

fun verifyCaseProtocol(value: JsonObject, group: CaseGroupProof, owner: RfidOwner) {
    val manifest = value.caseText("manifest_json")
    require(value.caseText("sha256") == protocolSha(manifest.toByteArray(Charsets.UTF_8)))
    val parsed = JsonParser.parseString(manifest).asJsonObject
    val keys = setOf("session", "events", "finalized_at", "signature_sha256")
    require(parsed.keySet() == keys && keys.all { parsed[it] == value[it] })
    val expectedSignature = group.finalizeRequest?.signature_data
    require(value.has("signature_sha256"))
    require(value["signature_sha256"].takeUnless { it.isJsonNull }?.asString == expectedSignature?.let(::signatureDigest))
    val d = requireNotNull(group.receipt.dispatch); val session = value.getAsJsonObject("session")
    group.finalizeRequest?.let { request ->
        require(request.project_id == d.project_id && request.event_ids == group.events.map { it.caseText("id") })
        require(request.session_type == if (group.receipt.action == "checkout") "checkout" else "checkin")
    }
    require(session.caseText("id") == group.sessionId && session.caseText("tenant_id") == owner.account.tenantId && session.caseText("started_by") == owner.account.userId)
    require(session.caseText("project_id") == d.project_id && session.caseText("session_type") == if (group.receipt.action == "checkout") "checkout" else "checkin")
    require(session.caseText("status") == "completed" && session.caseNumber("items_count") == group.events.sumOf { it.caseNumber("quantity") })
    val events = value.getAsJsonArray("events")
    require(events.toList() == group.events && value.getAsJsonArray("photos").size() == 0)
    require(!Instant.parse(session.caseText("ended_at")).isAfter(Instant.parse(value.caseText("finalized_at"))))
    require(session.get("signature_data")?.takeUnless { it.isJsonNull }?.asString.orEmpty() == expectedSignature.orEmpty())
}
