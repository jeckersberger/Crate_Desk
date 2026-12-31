package com.rentflow.scanner.domain.model

data class Project(
    val id: String,
    val name: String,
    val status: String,
    val color: String?,
    /** The project service keeps the customer name here; the web shows the same field as "Kunde". */
    val contact_name: String? = null,
    val start_date: String? = null,
    val end_date: String? = null,
)
