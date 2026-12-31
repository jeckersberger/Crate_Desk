package com.rentflow.scanner.ui.myday

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.Assignment
import com.rentflow.scanner.data.repository.Task
import com.rentflow.scanner.data.repository.Tour
import com.rentflow.scanner.ui.components.ButtonRow
import com.rentflow.scanner.ui.components.SideBySide
import com.rentflow.scanner.ui.components.TintedBadge
import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.displayDay
import com.rentflow.scanner.ui.components.displayMoment
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.theme.Error
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.theme.Warning

/** What the signed-in person has to do. */
@Composable
fun MyDayScreen(onBack: () -> Unit, onTour: (String) -> Unit, viewModel: MyDayViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()
    // Also after coming back from a tour or from the navigation app.
    LifecycleStartEffect(viewModel) { viewModel.reload(); onStopOrDispose {} }
    state.declining?.let { DeclineDialog({ viewModel.askDecline(null) }, viewModel::decline) }
    WorkScreen(stringResource(R.string.my_day_title), onBack) {
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        val day = state.day
        if (day == null) { if (state.loading) CircularProgressIndicator(Modifier.padding(16.dp)); return@WorkScreen }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        Part(R.string.my_day_tours, R.string.my_day_no_tours, day.tours, null, viewModel::reload) { TourCard(it) { onTour(it.id) } }
        Part(R.string.my_day_assignments, R.string.my_day_no_assignments, day.assignments, day.assignmentsHint, viewModel::reload) { AssignmentCard(it, !state.busy, viewModel) }
        Part(R.string.my_day_tasks, R.string.my_day_no_tasks, day.tasks, null, viewModel::reload) { TaskCard(it, !state.busy, viewModel) }
    }
}

/** "Not loaded" and "nothing there" are different answers, and one part never hides the others. */
@Composable
private fun <T> Part(title: Int, empty: Int, rows: List<T>?, hint: String?, retry: () -> Unit, row: @Composable (T) -> Unit) {
    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(title), style = MaterialTheme.typography.titleLarge)
        when {
            rows == null -> {
                Text(hint ?: stringResource(R.string.my_day_part_failed), color = MaterialTheme.colorScheme.onSurfaceVariant)
                OutlinedButton(onClick = retry) { Text(stringResource(R.string.retry)) }
            }
            rows.isEmpty() -> Text(stringResource(empty), color = MaterialTheme.colorScheme.onSurfaceVariant)
            else -> rows.forEach { row(it) }
        }
    }
}

@Composable
private fun TourCard(tour: Tour, onOpen: () -> Unit) {
    Card(onClick = onOpen, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            TourBadges(tour)
            Text(tour.to.ifBlank { tour.from }, style = MaterialTheme.typography.titleMedium)
            tour.departure?.let { Text(stringResource(R.string.tour_departure, displayMoment(it))) }
        }
    }
}

@Composable
internal fun TourBadges(tour: Tour) {
    ButtonRow {
        TintedBadge(tourType(tour.type), MaterialTheme.colorScheme.primary)
        TintedBadge(tourStatus(tour.status), when (tour.status) { "in_transit", "loading" -> Warning; "delivered", "completed" -> Success; else -> MaterialTheme.colorScheme.onSurfaceVariant })
    }
}

@Composable
private fun tourType(type: String): String = when (type) {
    "delivery" -> stringResource(R.string.tour_delivery)
    "pickup" -> stringResource(R.string.tour_pickup)
    "transfer" -> stringResource(R.string.tour_transfer)
    else -> stringResource(R.string.tour_title)
}

@Composable
private fun tourStatus(status: String): String = when (status) {
    "planned" -> stringResource(R.string.tour_planned)
    "loading" -> stringResource(R.string.tour_loading)
    "in_transit" -> stringResource(R.string.tour_in_transit)
    "delivered" -> stringResource(R.string.tour_delivered)
    "completed" -> stringResource(R.string.tour_completed)
    "cancelled" -> stringResource(R.string.tour_cancelled)
    else -> stringResource(R.string.unknown)
}

@Composable
private fun AssignmentCard(assignment: Assignment, enabled: Boolean, viewModel: MyDayViewModel) {
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            when (assignment.status) {
                "planned" -> TintedBadge(stringResource(R.string.assignment_open), Warning)
                "confirmed" -> TintedBadge(stringResource(R.string.assignment_confirmed), Success)
                "active" -> TintedBadge(stringResource(R.string.assignment_active), MaterialTheme.colorScheme.primary)
            }
            Text(assignment.project ?: assignment.role, style = MaterialTheme.typography.titleMedium)
            if (assignment.project != null && assignment.role.isNotBlank()) Text(assignment.role)
            Text(period(assignment))
            if (assignment.place.isNotBlank()) Text(assignment.place)
            if (assignment.notes.isNotBlank()) Text(assignment.notes, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (assignment.status == "planned") SideBySide(
                { half -> OutlinedButton(onClick = { viewModel.askDecline(assignment) }, enabled = enabled, modifier = half.heightIn(min = 56.dp)) { Text(stringResource(R.string.assignment_decline)) } },
                { half -> Button(onClick = { viewModel.accept(assignment) }, enabled = enabled, modifier = half.heightIn(min = 56.dp)) { Text(stringResource(R.string.assignment_accept)) } })
        }
    }
}

private fun period(assignment: Assignment): String {
    val from = assignment.startsAt?.let { displayMoment(it) } ?: displayDay(assignment.startDay)
    val to = assignment.endsAt?.let { displayMoment(it) } ?: assignment.endDay?.let(::displayDay)
    return if (to == null || to == from) from else "$from – $to"
}

@Composable
private fun TaskCard(task: Task, enabled: Boolean, viewModel: MyDayViewModel) {
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (task.urgent || task.status == "in_progress") ButtonRow {
                if (task.urgent) TintedBadge(stringResource(R.string.task_urgent), Error)
                if (task.status == "in_progress") TintedBadge(stringResource(R.string.task_running), MaterialTheme.colorScheme.primary)
            }
            Text(task.title, style = MaterialTheme.typography.titleMedium)
            task.dueDay?.let { due ->
                val moment = listOf(displayDay(due), task.dueTime.take(5)).filter { it.isNotBlank() }.joinToString(" ")
                Text(stringResource(if (task.overdue) R.string.task_overdue else R.string.task_due, moment),
                    color = if (task.overdue) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
            }
            if (task.about.isNotEmpty()) Text(task.about.joinToString(" · "), color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (task.description.isNotBlank()) Text(task.description, style = MaterialTheme.typography.bodyMedium)
            val finish: @Composable (Modifier) -> Unit = { Button(onClick = { viewModel.finish(task) }, enabled = enabled, modifier = it.heightIn(min = 56.dp)) { Text(stringResource(R.string.task_finish)) } }
            if (task.status == "in_progress") finish(Modifier.mainButton())
            else SideBySide({ half -> OutlinedButton(onClick = { viewModel.begin(task) }, enabled = enabled, modifier = half.heightIn(min = 56.dp)) { Text(stringResource(R.string.task_begin)) } }, finish)
        }
    }
}

@Composable
private fun DeclineDialog(onDismiss: () -> Unit, onDecline: (String) -> Unit) {
    var message by rememberSaveable { mutableStateOf("") }
    AlertDialog(onDismissRequest = onDismiss, title = { Text(stringResource(R.string.assignment_decline_title)) },
        text = { OutlinedTextField(message, { message = it.take(2000) }, Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.assignment_decline_note)) }, maxLines = 4) },
        confirmButton = { Button(onClick = { onDecline(message) }) { Text(stringResource(R.string.assignment_decline)) } },
        dismissButton = { OutlinedButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } })
}
