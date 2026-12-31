package com.rentflow.scanner.ui.createproject

import com.rentflow.scanner.data.api.CustomerDto
import org.junit.Assert.*
import org.junit.Test

/** BUG-023: the form produces exactly what the project service stores. */
class CreateProjectRequestTest {
    private val customer = CustomerDto("c1", "Muster GmbH", email = "", phone = "0911 1")
    private val form = CreateProjectUiState(name = " Fest ", startDate = "24.12.2026", endDate = "26.12.2026", venueStreet = "Hauptstr. 1",
        venuePostalCode = "90402", venueCity = "Nürnberg", customerQuery = "Muster GmbH", selectedCustomer = customer)
    private fun error(state: CreateProjectUiState) = runCatching { state.toRequest() }.exceptionOrNull()?.message

    @Test fun addressDatesAndCustomerAreMapped() {
        val request = form.toRequest()
        assertEquals("Fest", request.name); assertEquals("Hauptstr. 1, 90402 Nürnberg", request.venue_address)
        assertEquals("2026-12-24", request.start_date); assertEquals("2026-12-26", request.end_date)
        assertEquals("c1", request.customer_id); assertEquals("Muster GmbH", request.contact_name)
        assertNull(request.contact_email); assertEquals("0911 1", request.contact_phone); assertNull(request.notes)
    }

    @Test fun optionalFieldsMayStayEmpty() {
        val request = CreateProjectUiState(name = "Fest").toRequest()
        assertNull(request.venue_address); assertNull(request.start_date); assertNull(request.customer_id)
        assertEquals("Nürnberg", CreateProjectUiState(name = "Fest", venueCity = "Nürnberg").toRequest().venue_address)
    }

    @Test fun invalidInputIsRefusedBeforeSending() {
        assertTrue(error(form.copy(name = " "))!!.contains("erforderlich"))
        assertTrue(error(form.copy(name = "x".repeat(256)))!!.contains("zu lang"))
        assertTrue(error(form.copy(startDate = "31.02.2026"))!!.contains("gültiges Datum"))
        assertTrue(error(form.copy(endDate = "23.12.2026"))!!.contains("vor dem Start"))
        assertTrue("A typed but not chosen customer must not be dropped silently", error(form.copy(selectedCustomer = null))!!.contains("Kunden"))
    }
}
