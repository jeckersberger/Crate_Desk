package com.rentflow.scanner.ui.createproject

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.CreateCustomerRequest
import com.rentflow.scanner.data.api.CreateProjectRequest
import com.rentflow.scanner.data.api.CustomerDto
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.parseDayInput
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.LocalDate
import javax.inject.Inject

data class CreateProjectUiState(
    // Project
    val name: String = "",
    val startDate: String = "",
    val endDate: String = "",
    val notes: String = "",
    // Venue
    val venueStreet: String = "",
    val venueCity: String = "",
    val venuePostalCode: String = "",
    // Customer search
    val customerQuery: String = "",
    val customerResults: List<CustomerDto> = emptyList(),
    val selectedCustomer: CustomerDto? = null,
    val isSearching: Boolean = false,
    /** Query whose result is shown; distinguishes "nothing found" from "not searched yet". */
    val searchedQuery: String? = null,
    val searchError: String? = null,
    // New customer
    val showNewCustomer: Boolean = false,
    val newCustomerName: String = "",
    val newCustomerEmail: String = "",
    val newCustomerPhone: String = "",
    val newCustomerStreet: String = "",
    val newCustomerCity: String = "",
    val newCustomerPostalCode: String = "",
    // State
    val isLoading: Boolean = false,
    val error: String? = null,
    val createdProjectName: String? = null,
)

/** Turns the form into the request the project service accepts, or fails with a message for the user. */
internal fun CreateProjectUiState.toRequest(): CreateProjectRequest {
    val title = name.trim()
    require(title.isNotEmpty()) { text(R.string.project_name_required) }
    require(title.length <= 255) { text(R.string.project_name_too_long_no_more) }
    require(customerQuery.isBlank() || selectedCustomer != null) { text(R.string.choose_customer_from_list_or_clear) }
    fun day(text: String, label: String): LocalDate? = text.trim().takeIf { it.isNotEmpty() }?.let {
        requireNotNull(parseDayInput(it)) { text(R.string.not_valid_date_dd_mm_yyyy, label) }
    }
    val start = day(startDate, text(R.string.create_project_start))
    val end = day(endDate, text(R.string.create_project_end))
    require(start == null || end == null || !end.isBefore(start)) { text(R.string.end_before_start) }
    val town = listOf(venuePostalCode, venueCity).map(String::trim).filter(String::isNotEmpty).joinToString(" ")
    val venue = listOf(venueStreet.trim(), town).filter(String::isNotEmpty).joinToString(", ")
    return CreateProjectRequest(
        name = title,
        customer_id = selectedCustomer?.id,
        contact_name = selectedCustomer?.company_name,
        contact_email = selectedCustomer?.email?.ifBlank { null },
        contact_phone = selectedCustomer?.phone?.ifBlank { null },
        venue_address = venue.ifEmpty { null },
        start_date = start?.toString(),
        end_date = end?.toString(),
        notes = notes.trim().ifEmpty { null },
    )
}

@HiltViewModel
class CreateProjectViewModel @Inject constructor(
    private val scannerRepository: ScannerRepository,
) : ViewModel() {
    private val _uiState = MutableStateFlow(CreateProjectUiState())
    val uiState: StateFlow<CreateProjectUiState> = _uiState

    private var searchJob: Job? = null

    fun updateName(v: String) { _uiState.update { it.copy(name = v) } }
    fun updateStartDate(v: String) { _uiState.update { it.copy(startDate = v) } }
    fun updateEndDate(v: String) { _uiState.update { it.copy(endDate = v) } }
    fun updateNotes(v: String) { _uiState.update { it.copy(notes = v) } }
    fun updateVenueStreet(v: String) { _uiState.update { it.copy(venueStreet = v) } }
    fun updateVenueCity(v: String) { _uiState.update { it.copy(venueCity = v) } }
    fun updateVenuePostalCode(v: String) { _uiState.update { it.copy(venuePostalCode = v) } }

    // Customer search with debounce
    fun updateCustomerQuery(query: String) {
        _uiState.update { it.copy(customerQuery = query, selectedCustomer = null, customerResults = emptyList(), searchedQuery = null, searchError = null, isSearching = false) }
        searchJob?.cancel()
        val term = query.trim()
        if (term.length < 2) return
        searchJob = viewModelScope.launch {
            delay(300)
            _uiState.update { it.copy(isSearching = true) }
            scannerRepository.searchCustomers(term).onSuccess { results ->
                _uiState.update { it.copy(customerResults = results, isSearching = false, searchedQuery = term) }
            }.onFailure { e ->
                _uiState.update { it.copy(isSearching = false, searchError = e.message ?: text(R.string.customer_search_failed)) }
            }
        }
    }

    fun selectCustomer(customer: CustomerDto) {
        searchJob?.cancel()
        _uiState.update {
            it.copy(
                selectedCustomer = customer,
                customerQuery = customer.company_name,
                customerResults = emptyList(),
            )
        }
    }

    fun clearCustomer() {
        _uiState.update { it.copy(selectedCustomer = null, customerQuery = "") }
    }

    // New customer
    fun toggleNewCustomer() {
        _uiState.update { it.copy(showNewCustomer = !it.showNewCustomer, error = null) }
    }

    fun updateNewCustomerName(v: String) { _uiState.update { it.copy(newCustomerName = v) } }
    fun updateNewCustomerEmail(v: String) { _uiState.update { it.copy(newCustomerEmail = v) } }
    fun updateNewCustomerPhone(v: String) { _uiState.update { it.copy(newCustomerPhone = v) } }
    fun updateNewCustomerStreet(v: String) { _uiState.update { it.copy(newCustomerStreet = v) } }
    fun updateNewCustomerCity(v: String) { _uiState.update { it.copy(newCustomerCity = v) } }
    fun updateNewCustomerPostalCode(v: String) { _uiState.update { it.copy(newCustomerPostalCode = v) } }

    fun saveNewCustomer() {
        val state = _uiState.value
        if (state.isLoading) return
        if (state.newCustomerName.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.customer_name_required)) }
            return
        }
        if (state.newCustomerStreet.isBlank() || state.newCustomerCity.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.address_street_city_required)) }
            return
        }

        viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null) }
            scannerRepository.createCustomer(
                CreateCustomerRequest(
                    company_name = state.newCustomerName.trim(),
                    email = state.newCustomerEmail.trim().ifBlank { null },
                    phone = state.newCustomerPhone.trim().ifBlank { null },
                    billing_address_street = state.newCustomerStreet.trim(),
                    billing_address_city = state.newCustomerCity.trim(),
                    billing_address_zip = state.newCustomerPostalCode.trim().ifBlank { null },
                    billing_address_country = "DE",
                )
            ).fold(
                onSuccess = { customer ->
                    _uiState.update {
                        it.copy(
                            isLoading = false,
                            selectedCustomer = customer,
                            customerQuery = customer.company_name,
                            showNewCustomer = false,
                            newCustomerName = "",
                            newCustomerEmail = "",
                            newCustomerPhone = "",
                            newCustomerStreet = "",
                            newCustomerCity = "",
                            newCustomerPostalCode = "",
                        )
                    }
                },
                onFailure = { e ->
                    _uiState.update { it.copy(isLoading = false, error = e.message) }
                },
            )
        }
    }

    fun submit() {
        val state = _uiState.value
        if (state.isLoading) return
        val request = try { state.toRequest() }
        catch (e: IllegalArgumentException) { _uiState.update { it.copy(error = e.message) }; return }

        viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null) }
            scannerRepository.createProject(request).fold(
                onSuccess = {
                    _uiState.update { it.copy(isLoading = false, createdProjectName = state.name.trim()) }
                },
                onFailure = { e ->
                    _uiState.update { it.copy(isLoading = false, error = e.message) }
                },
            )
        }
    }

    fun reset() {
        _uiState.value = CreateProjectUiState()
    }
}
