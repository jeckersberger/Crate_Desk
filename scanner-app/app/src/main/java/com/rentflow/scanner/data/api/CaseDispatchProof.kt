package com.rentflow.scanner.data.api

import com.google.gson.*
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.PendingCaseAction
import com.rentflow.scanner.i18n.text
import java.security.MessageDigest
import java.time.Instant

internal val caseGson = GsonBuilder().serializeNulls().create()
internal fun caseManifest(value: Any, manifest: String, hash: String) {
    val tree = caseGson.toJsonTree(value).asJsonObject.apply { remove("sha256"); remove("manifest_json") }
    val computed = MessageDigest.getInstance("SHA-256").digest(manifest.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    require(hash.matches(Regex("[0-9a-f]{64}")) && hash == computed && manifestCovers(JsonParser.parseString(manifest), tree)) { text(R.string.flightcase_receipt_does_not_match_its) }
}
fun CasePolicy.validate(snapshot: FlightcaseSnapshot, tenant: String) {
    require(case_id == snapshot.`case`.id && tenant_id == tenant && revision >= 0)
    require(items.map { it.equipment_id }.toSet() == snapshot.items.map { it.equipment_id }.toSet() && items.map { it.equipment_id }.distinct().size == items.size)
    require(items.all { it.requirement_level in listOf("mandatory", "recommended", "optional") })
}
fun CaseDispatch.validate(tenant: String) {
    listOf(id, case_id, project_id, actor_id).forEach(::requireUuid)
    require(tenant_id == tenant && snapshot.`case`.id == case_id && revision >= 1)
    snapshot.validate(tenant); policy.validate(snapshot, tenant); Instant.parse(created_at); Instant.parse(updated_at)
    require(status in listOf("draft", "prepared", "checked_out", "returned", "cancelled"))
    require(lines.isNotEmpty() && lines.size <= 500 && lines.map { it.equipment_id }.distinct().size == lines.size)
    lines.forEach {
        require(snapshot.items.any { item -> item.equipment_id == it.equipment_id })
        requireUuid(it.equipment_id); requireUuid(it.allocation_id); it.from_location_id?.let(::requireUuid)
        require(it.quantity in 1..1_000_000L && it.checked_out in 0..it.quantity && it.returned >= 0 && it.returned_damaged >= 0 && it.outstanding >= 0)
        require(it.returned + it.returned_damaged + it.outstanding == it.checked_out)
        if (status in listOf("draft", "prepared", "cancelled")) require(it.checked_out == 0L)
        else require(it.checked_out == it.quantity)
    }
    require(status != "returned" || (container_returned && lines.all { it.outstanding == 0L }))
    require(status != "checked_out" || (!container_returned || lines.any { it.outstanding > 0 }))
    if (status in listOf("draft", "prepared", "cancelled")) require(!container_returned)
    check?.validate(this)
}
fun CaseCheckReport.validate(dispatch: CaseDispatch) {
    requireUuid(id); requireUuid(actor_id); require(dispatch_id == dispatch.id && dispatch_revision in 1..dispatch.revision)
    Instant.parse(accepted_at); caseManifest(this, manifest_json, sha256)
    require(measurements.map { it.equipment_id }.distinct().size == measurements.size)
    require(measurements.map { it.equipment_id }.toSet() == dispatch.snapshot.items.map { it.equipment_id }.toSet())
    measurements.forEach { require(it.quantity == null || it.quantity in 0..1_000_000) }
    require(observations.size <= 1000)
    val expectedDecisions = dispatch.snapshot.items.map { item ->
        val actual = measurements.single { it.equipment_id == item.equipment_id }.quantity
        val bound = dispatch.lines.find { it.equipment_id == item.equipment_id }?.quantity ?: 0L
        val level = dispatch.policy.items.single { it.equipment_id == item.equipment_id }.requirement_level
        val missing = if (actual == null) 0L else maxOf(item.quantity - actual, 0)
        val kind = when { actual == null -> "uncounted"; actual != bound -> "binding"; missing > 0 -> "missing"; else -> "ok" }
        val severity = when (kind) { "uncounted", "binding" -> "blocker"; "missing" -> when(level) { "mandatory" -> "blocker"; "recommended" -> "warning"; else -> "info" }; else -> "none" }
        CaseDecision(item.equipment_id, level, item.quantity, actual, bound, missing, severity, "$kind:${item.equipment_id}")
    }.toMutableList()
    observations.forEachIndexed { index, ob ->
        require(ob.kind in listOf("rfid", "barcode") && ob.value.isNotBlank() && ob.value.toByteArray().size <= 255)
        if (ob.kind == "rfid" && ob.equipment_id != null) require(ob.rfid_revision != null && ob.rfid_revision >= 0)
        if (ob.equipment_id == null || dispatch.snapshot.items.none { it.equipment_id == ob.equipment_id })
            expectedDecisions.add(CaseDecision(ob.equipment_id ?: "00000000-0000-0000-0000-000000000000", "mandatory", 0, null, 0, 0, "blocker", "observation:$index"))
    }
    require(decisions.size == expectedDecisions.size && decisions.toSet() == expectedDecisions.toSet()) { text(R.string.content_decision_does_not_match_quantities) }
    require(decisions.all { it.severity in listOf("blocker", "warning", "info", "none") })
    require(eligible == decisions.none { it.severity == "blocker" })
    require(warning_ids.distinct().size == warning_ids.size && warning_ids.toSet() == decisions.filter { it.severity == "warning" }.map { it.code }.toSet())
}
fun CaseDispatchReceipt.validate(owner: QueueOwner, pending: PendingCaseAction? = null) {
    listOf(operation_id, actor_id).forEach(::requireUuid); require(tenant_id == owner.tenantId); Instant.parse(accepted_at)
    caseManifest(this, manifest_json, sha256)
    val after = requireNotNull(dispatch); after.validate(owner.tenantId); require(policy == null)
    require(action in listOf("create", "replace", "prepare", "check", "checkout", "return", "cancel"))
    require(movements.map { it.equipment_id }.distinct().size == movements.size)
    if (action !in listOf("checkout", "return")) require(movements.isEmpty())
    if (pending == null) return
    require(operation_id == pending.operation && action == pending.action && actor_id == owner.userId)
    require(Instant.parse(after.updated_at) == Instant.parse(accepted_at))
    pending.create?.let { c ->
        require(after.case_id == c.case_id && after.project_id == c.project_id && after.actor_id == owner.userId && after.revision == 1L && after.status == "draft")
        require(after.id == caseUuid(owner.tenantId, "case-dispatch:${c.operation_id}") && after.created_at == after.updated_at && !after.container_returned && after.check == null)
        require(after.notes == c.notes && after.lines.map { it.plan() }.toSet() == c.lines.toSet())
        require(after.snapshot.`case`.revision == c.expected_case_revision && after.policy.revision == c.expected_policy_revision)
        return
    }
    val before = requireNotNull(pending.before); val c = requireNotNull(pending.command)
    require(after.id == pending.target && after.id == before.id && after.revision == c.expected_revision + 1 && before.revision == c.expected_revision)
    require(after.case_id == before.case_id && after.project_id == before.project_id && after.actor_id == before.actor_id && after.created_at == before.created_at)
    if (action != "replace") require(after.notes == before.notes)
    if (action !in listOf("prepare", "check")) require(after.check == before.check)
    if (action !in listOf("checkout", "return")) require(after.container_returned == before.container_returned)
    if (action != "prepare") require(after.snapshot == before.snapshot && after.policy == before.policy)
    if (action !in listOf("checkout", "return", "replace")) require(after.lines == before.lines)
    when (action) {
        "replace" -> require(before.status == "draft" && after.status == "draft" && after.lines.map { it.plan() }.toSet() == c.lines.toSet() && after.notes == c.notes)
        "prepare" -> require(before.status == "draft" && after.status == "prepared" && after.check == null)
        "check" -> { val check = requireNotNull(after.check)
            require(before.status == "prepared" && after.status == "prepared" && check.dispatch_revision == after.revision && check.actor_id == owner.userId)
            require(check.id == caseUuid(owner.tenantId, "case-dispatch-check:${c.operation_id}") && check.accepted_at == accepted_at)
            require(check.measurements == c.measurements && check.observations == c.observations) }
        "cancel" -> require(before.status in listOf("draft", "prepared") && after.status == "cancelled")
        "checkout", "return" -> validateCaseMovements(pending, this)
    }
}
fun CaseResolution.validate(pending: PendingCaseAction, owner: QueueOwner) {
    require(operation_id == pending.operation && tenant_id == owner.tenantId && actor_id == owner.userId && target_id == pending.target && action == pending.action)
    require(command == caseGson.toJsonTree(pending.create ?: pending.command))
    Instant.parse(resolved_at); require(outcome in listOf("accepted", "cancelled") && (receipt != null) == (outcome == "accepted"))
    receipt?.validate(owner, pending)
}
