package com.rentflow.scanner.data.api

/** Nullable required fields deliberately reject missing/malformed JSON, rather than defaulting to zero. */
data class ProjectAllocationDto(
    val id: String? = null,
    val project_id: String? = null,
    val equipment_id: String? = null,
    val quantity: Int? = null,
    val checked_out: Int? = null,
    val returned: Int? = null,
    val returned_damaged: Int? = null,
    val outstanding: Int? = null,
    val source_kind: String? = null,
    val requirement_id: String? = null,
    val status: String? = "planned",
    val allocated_from: String? = null,
    val allocated_until: String? = null,
    val notes: String? = null,
)
