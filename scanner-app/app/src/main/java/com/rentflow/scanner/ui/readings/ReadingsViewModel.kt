package com.rentflow.scanner.ui.readings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.ConditionRepository
import com.rentflow.scanner.data.repository.Meter
import com.rentflow.scanner.data.repository.ReadingKind
import com.rentflow.scanner.data.repository.ReadingScope
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.util.UUID
import javax.inject.Inject

/** [operation] belongs to the typed value: sending it again after a broken connection notes it only once. */
data class ReadingRow(val meter: Meter, val input: String = "", val lower: Boolean = false, val error: String? = null,
    val operation: String = UUID.randomUUID().toString()) {
    /** The value only counts after someone confirmed that the meter really shows less. */
    val needsReason: Boolean get() = meter.kind.parse(input)?.let(meter::drops) == true
}

data class ReadingsUiState(val rows: List<ReadingRow> = emptyList(), val busy: Boolean = false, val error: String? = null) {
    val ready: Boolean get() = !busy && rows.any { it.input.isNotBlank() }
}

@HiltViewModel
class ReadingsViewModel @Inject constructor(private val repository: ConditionRepository) : ViewModel() {
    private val mutable = MutableStateFlow(ReadingsUiState())
    val state: StateFlow<ReadingsUiState> = mutable
    private var scope: ReadingScope? = null

    fun open(wanted: ReadingScope) { if (scope != wanted) { scope = wanted; reload() } }

    fun reload() {
        val wanted = scope ?: return
        viewModelScope.launch {
            mutable.value = ReadingsUiState(busy = true)
            try { mutable.value = ReadingsUiState(repository.meters(wanted).map { ReadingRow(it) }) }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutable.value = ReadingsUiState(error = text(R.string.readings_failed, e.message)) }
        }
    }

    fun type(key: String, input: String) = change(key) { it.copy(input = input, lower = false, error = null, operation = UUID.randomUUID().toString()) }
    fun confirmLower(key: String, lower: Boolean) = change(key) { it.copy(lower = lower, error = null) }

    /** Every meter is saved on its own; what fails keeps its value and says why. */
    fun save() {
        val wanted = scope ?: return
        if (!state.value.ready) return
        mutable.update { it.copy(busy = true) }
        viewModelScope.launch {
            try {
                state.value.rows.filter { it.input.isNotBlank() }.forEach { row ->
                    val done = store(wanted, row)
                    mutable.update { s -> s.copy(rows = s.rows.map { if (it.meter.key == row.meter.key) done else it }) }
                }
            } finally { mutable.update { it.copy(busy = false) } }
        }
    }

    private suspend fun store(wanted: ReadingScope, row: ReadingRow): ReadingRow {
        val value = row.meter.kind.parse(row.input)
            ?: return row.copy(error = text(if (row.meter.kind == ReadingKind.FUEL) R.string.readings_wrong_percent else R.string.readings_wrong_value))
        if (row.needsReason && !row.lower) return row.copy(error = text(R.string.readings_lower, row.meter.kind.display(requireNotNull(row.meter.before))))
        return try {
            val noted = repository.note(wanted, row.meter, value, row.lower, row.operation)
            // At the device itself the new value is the one the next is compared with.
            ReadingRow(row.meter.copy(stored = noted, before = if (wanted is ReadingScope.Device) noted else row.meter.before))
        }
        catch (e: CancellationException) { throw e }
        catch (e: Exception) { row.copy(error = e.message) }
    }

    private fun change(key: String, edit: (ReadingRow) -> ReadingRow) {
        if (state.value.busy) return
        mutable.update { s -> s.copy(rows = s.rows.map { if (it.meter.key == key) edit(it) else it }) }
    }
}
