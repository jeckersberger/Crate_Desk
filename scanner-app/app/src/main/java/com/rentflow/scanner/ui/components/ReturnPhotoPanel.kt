package com.rentflow.scanner.ui.components

import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.foundation.layout.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.layout.ContentScale
import coil.compose.AsyncImage
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.ReturnPhotoUpload

@Composable
fun ReturnPhotoPanel(photos: List<ReturnPhotoUpload>, busy: Boolean, retry: () -> Unit) {
    if (photos.isEmpty()) return
    var showConfirmed by remember { mutableStateOf(false) }
    var pendingLimit by remember { mutableIntStateOf(20) }
    val confirmed = photos.filter { it.receipt != null }
    val pending = photos.filter { it.receipt == null }
    Text(stringResource(R.string.return_photos_uploaded_confirmed, confirmed.size, photos.size))
    pending.take(pendingLimit).forEach { PhotoStatusRow(it) }
    if (pending.size > pendingLimit) TextButton(onClick = { pendingLimit += 20 }) { Text(stringResource(R.string.show_more_pending_photos, pending.size - pendingLimit)) }
    if (pending.isNotEmpty()) TextButton(onClick = retry, enabled = !busy) {
        Text(if (busy) stringResource(R.string.checking_photos) else stringResource(R.string.upload_pending_photos_check_again))
    }
    if (confirmed.isNotEmpty()) TextButton(onClick = { showConfirmed = !showConfirmed }) {
        Text(if (showConfirmed) stringResource(R.string.hide_confirmed_photos) else stringResource(R.string.show_confirmed_photos, confirmed.size))
    }
    if (showConfirmed) {
        confirmed.sortedByDescending { it.receipt!!.created_at }.take(20).forEach { PhotoStatusRow(it) }
        if (confirmed.size > 20) Text(stringResource(R.string.last_20_confirmed_photos_shown_older))
    }
    if (pending.any { it.error != null }) Text(stringResource(R.string.photo_errors_do_not_change_confirmed), style = MaterialTheme.typography.bodySmall)
}

@Composable
private fun PhotoStatusRow(photo: ReturnPhotoUpload) {
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        AsyncImage(model = photo.uri, contentDescription = stringResource(R.string.return_photo, photo.equipmentName.orEmpty()),
            modifier = Modifier.size(56.dp), contentScale = ContentScale.Crop)
        Column(Modifier.weight(1f)) {
            Text(photo.equipmentName?.takeIf { it.isNotBlank() } ?: stringResource(R.string.item_without_saved_name))
            Text(photo.projectName?.takeIf { it.isNotBlank() } ?: stringResource(R.string.project_without_saved_name), style = MaterialTheme.typography.bodySmall)
            Text(if (photo.receipt != null) stringResource(R.string.upload_confirmed) else photo.error ?: stringResource(R.string.saved_on_device_upload_pending),
                color = if (photo.receipt != null) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error)
        }
    }
}
