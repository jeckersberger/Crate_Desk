package com.rentflow.scanner.ui.myday

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.data.repository.Assignment
import com.rentflow.scanner.data.repository.MyDay
import com.rentflow.scanner.data.repository.MyDayRepository
import com.rentflow.scanner.data.repository.Task
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

data class MyDayUiState(val day: MyDay? = null, val loading: Boolean = false, val busy: Boolean = false, val error: String? = null, val declining: Assignment? = null)

@HiltViewModel
class MyDayViewModel @Inject constructor(private val repository: MyDayRepository) : ViewModel() {
    private val mutable = MutableStateFlow(MyDayUiState())
    val state: StateFlow<MyDayUiState> = mutable

    fun reload() {
        if (state.value.loading) return
        mutable.update { it.copy(loading = true) }
        viewModelScope.launch { try { val day = repository.load(); mutable.update { it.copy(day = day) } } finally { mutable.update { it.copy(loading = false) } } }
    }

    fun accept(assignment: Assignment) = act { repository.answer(assignment, true, "") }
    fun askDecline(assignment: Assignment?) = mutable.update { it.copy(declining = assignment) }
    fun decline(message: String) {
        val assignment = state.value.declining ?: return
        mutable.update { it.copy(declining = null) }
        act { repository.answer(assignment, false, message) }
    }
    fun begin(task: Task) = act { repository.begin(task) }
    fun finish(task: Task) = act { repository.finish(task) }

    /** Afterwards the server says what is left, also when someone else was faster. */
    private fun act(work: suspend () -> Unit) {
        if (state.value.busy) return
        mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            try { work() }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutable.update { it.copy(error = e.message) } }
            finally { mutable.update { it.copy(busy = false) } }
            reload()
        }
    }
}
