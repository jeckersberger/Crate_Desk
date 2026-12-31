package com.rentflow.scanner.ui.components

import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.ResolverStyle
import java.util.Locale

// The order of day, month and year belongs to the language, so the patterns are texts too.
private val day get() = DateTimeFormatter.ofPattern(text(R.string.date_format), Locale.ROOT)
private val moment get() = DateTimeFormatter.ofPattern(text(R.string.date_time_format), Locale.ROOT)
private val DAY_INPUT = DateTimeFormatter.ofPattern("d.M.uuuu", Locale.GERMANY).withResolverStyle(ResolverStyle.STRICT)

/** Project dates are calendar days sent as midnight UTC; a time zone conversion could shift the day. */
internal fun calendarDay(value: String?): LocalDate? =
    value?.take(10)?.let { runCatching { LocalDate.parse(it) }.getOrNull() }

internal fun displayDay(value: String?): String = calendarDay(value)?.format(day) ?: text(R.string.date_unknown)

/** Points in time are shown in the time zone of the device. */
internal fun displayMoment(value: String?, zone: ZoneId = ZoneId.systemDefault()): String =
    value?.let { runCatching { OffsetDateTime.parse(it).toInstant() }.getOrNull() }
        ?.let { moment.withZone(zone).format(it) } ?: text(R.string.time_unknown)

internal fun displayMoment(millis: Long, zone: ZoneId = ZoneId.systemDefault()): String =
    if (millis <= 0) text(R.string.time_unknown) else moment.withZone(zone).format(Instant.ofEpochMilli(millis))

/** Reads TT.MM.JJJJ and rejects impossible days such as 31.02. */
internal fun parseDayInput(text: String): LocalDate? =
    runCatching { LocalDate.parse(text.trim(), DAY_INPUT) }.getOrNull()?.takeIf { it.year in 2000..2199 }
