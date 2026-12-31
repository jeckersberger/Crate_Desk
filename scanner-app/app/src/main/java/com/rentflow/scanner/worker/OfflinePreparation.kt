package com.rentflow.scanner.worker

import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.BookingProtocolRepository
import com.rentflow.scanner.data.repository.BookingRecovery
import com.rentflow.scanner.data.repository.LocationStockRepository
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.ui.components.calendarDay
import kotlinx.coroutines.CancellationException
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** Runs once the queue is empty: finishes bookings that were set aside and keeps the next packing lists. */
class OfflinePreparation @Inject constructor(private val tokens: TokenManager, private val recovery: BookingRecovery,
    private val protocols: BookingProtocolRepository, private val photos: ReturnPhotoRepository,
    private val projects: ProjectRepository, private val locations: LocationStockRepository) {
    suspend fun run(today: LocalDate = LocalDate.now()) {
        if (tokens.currentOwner() == null) return
        step { recovery.settleParked() }
        step { protocols.retryPending() }
        step { photos.uploadPending() }
        step {
            val next = projects.listActiveProjects().getOrThrow().nextForOffline(today)
            val articles = projects.prepareOffline(next, REFRESH_AFTER)
            if (articles.isNotEmpty()) { locations.catalogOrKept(); locations.stocks(articles) }
        }
    }

    /** Every step is a convenience; what fails here is repeated at the next connection or by hand. */
    private suspend fun step(block: suspend () -> Unit) = try { block() }
        catch (e: CancellationException) { throw e }
        catch (_: Exception) { }

    private companion object { val REFRESH_AFTER: Long = TimeUnit.MINUTES.toMillis(30) }
}

/** Projects that run now or start within three days: first the next starts, then the ones that began last. */
internal fun List<Project>.nextForOffline(today: LocalDate, limit: Int = 5): List<Project> = mapNotNull { project ->
    calendarDay(project.start_date)?.let { it to project }
}.filter { (start, project) -> start <= today.plusDays(3) && (calendarDay(project.end_date) ?: start) >= today }
    .sortedWith(compareBy({ (start, _) -> start < today }, { (start, _) -> Math.abs(ChronoUnit.DAYS.between(today, start)) }))
    .map { it.second }.take(limit)
