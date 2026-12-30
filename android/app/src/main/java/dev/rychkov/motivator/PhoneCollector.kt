package dev.rychkov.motivator

import android.content.Context
import android.os.Build
import android.util.Log
import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.HealthConnectFeatures
import androidx.health.connect.client.records.HeartRateRecord
import androidx.health.connect.client.time.TimeRangeFilter
import dev.rychkov.collect.BandApp
import dev.rychkov.collect.HealthReader
import dev.rychkov.collect.SentRecords
import dev.rychkov.collect.UsageReader
import focus.Focus
import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import java.io.File
import java.time.Instant
import java.util.TimeZone
import java.util.concurrent.Executors

object PhoneCollector {
    private const val PREFS = "phone"
    private const val SENT = "health_sent"
    private const val HEALTH_FAILED = "health_failed"
    private const val SEND_FAILED = "send_failed"
    private const val PROBLEM = "problem"
    private const val SENT_AT = "sent_at"
    private const val BAND_WRITTEN = "band_written_ms"
    private const val EVERY_MS = 60_000L
    private const val BAND_BEATS_MS = 12L * 60 * 60 * 1000

    val healthNeeded = setOf(HealthReader.sleep, HealthReader.exercise)
    val healthWanted = healthNeeded + HealthReader.heartRate + HealthReader.totalCalories +
        HealthReader.activeCalories + HealthReader.bodyPermissions

    private val worker = Executors.newSingleThreadExecutor()
    private var ranAt = 0L
    private var ranWith = ""

    fun healthAvailable(context: Context) =
        HealthConnectClient.getSdkStatus(context) == HealthConnectClient.SDK_AVAILABLE

    private fun readsInBackground(context: Context) = healthAvailable(context) && runCatching {
        HealthConnectClient.getOrCreate(context).features
            .getFeatureStatus(HealthConnectFeatures.FEATURE_READ_HEALTH_DATA_IN_BACKGROUND) == HealthConnectFeatures.FEATURE_STATUS_AVAILABLE
    }.getOrDefault(false)

    private fun background(context: Context) = if (readsInBackground(context)) setOf(HealthReader.background) else emptySet()

    fun needed(context: Context) = healthNeeded + background(context)

    fun wanted(context: Context) = healthWanted + background(context)

    fun granted(context: Context): Set<String> {
        if (!healthAvailable(context)) return emptySet()
        return runCatching {
            runBlocking { HealthConnectClient.getOrCreate(context).permissionController.getGrantedPermissions() }
        }.getOrDefault(emptySet())
    }

    fun bandWrittenAt(context: Context): Long = prefs(context).getLong(BAND_WRITTEN, 0L)

    fun state(context: Context): String {
        val prefs = prefs(context)
        val health = healthState(context, granted(context), needed(context), prefs.getBoolean(HEALTH_FAILED, false))
        val opensBand = !BandFetch.wanted(context) || BandFetch.allowed(context)
        return JSONObject()
            .put("health", if (health == "ok" && !opensBand) "ask" else health)
            .put("usage", usageState(UsageReader.hasAccess(context), prefs.getBoolean(SEND_FAILED, false)))
            .put("notify", if (ChatAlerts.allowed(context)) "ok" else "ask")
            .put("battery", if (ChatAlerts.unrestricted(context)) "ok" else "ask")
            .put("error", prefs.getString(PROBLEM, ""))
            .put("sent_at", prefs.getLong(SENT_AT, 0L))
            .toString()
    }

    fun collect(context: Context, force: Boolean, background: Boolean = false, done: () -> Unit) {
        val app = context.applicationContext
        worker.execute {
            val now = System.currentTimeMillis()
            val access = "${granted(app).size} ${UsageReader.hasAccess(app)}"
            if (force || access != ranWith || now - ranAt >= EVERY_MS) {
                ranAt = now
                ranWith = access
                runCatching { run(app, now, background) }.onFailure {
                    Log.w("PhoneCollector", "данные телефона не собраны", it)
                    prefs(app).edit().putBoolean(SEND_FAILED, true).putString(PROBLEM, describe(it)).apply()
                }
            }
            done()
        }
    }

    fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun healthState(context: Context, granted: Set<String>, required: Set<String>, failed: Boolean) = when {
        !healthAvailable(context) -> "unavailable"
        !granted.containsAll(required) -> "ask"
        failed -> "failed"
        else -> "ok"
    }

    private fun usageState(access: Boolean, failed: Boolean) = when {
        !access -> "ask"
        failed -> "failed"
        else -> "ok"
    }

    private fun describe(problem: Throwable) = "${problem.javaClass.simpleName}: ${problem.message ?: ""}".take(300)

    private fun run(context: Context, now: Long, background: Boolean) {
        val zone = TimeZone.getDefault()
        Focus.setTimeZone(zone.id, zone.getOffset(now) / 1000L)
        Focus.configure(
            BuildConfig.INGEST_URL,
            BuildConfig.INGEST_TOKEN,
            Build.MODEL ?: "phone",
            BuildConfig.CHAT_ID,
            File(context.filesDir, "phone").absolutePath,
        )
        val problems = ArrayList<String>()
        val granted = granted(context)
        val health = if (!background || HealthReader.background in granted) {
            runCatching { recordHealth(context, granted, now) }
                .onSuccess { problems += it }
                .onFailure { problems += describe(it) }
        } else {
            null
        }
        val healthFailed = health?.isFailure ?: prefs(context).getBoolean(HEALTH_FAILED, false)
        val usage = UsageReader.hasAccess(context)
        val sending = runCatching { send(context, usage, zone, now) }.onFailure { problems += describe(it) }
        val report = runCatching {
            Focus.chatSync(
                BuildConfig.VERSION_NAME,
                healthState(context, granted, healthNeeded, healthFailed || sending.isFailure),
                usageState(usage, sending.isFailure),
                problems.joinToString("; ").take(300),
                now,
            )
        }.onFailure { problems += describe(it) }
        val sendFailed = sending.isFailure || report.isFailure
        val edit = prefs(context).edit()
            .putBoolean(HEALTH_FAILED, healthFailed)
            .putBoolean(SEND_FAILED, sendFailed)
            .putString(PROBLEM, problems.joinToString("; ").take(300))
        if (!sendFailed) edit.putLong(SENT_AT, now)
        edit.apply()
    }

    private fun recordHealth(context: Context, granted: Set<String>, now: Long): List<String> {
        if (!HealthReader.readsAnything(granted)) return emptyList()
        val client = HealthConnectClient.getOrCreate(context)
        val found = HealthReader.Found()
        val lines = runBlocking {
            HealthReader.read(client, granted, now, found)
            HealthReader.lines(context, client, granted, found)
        }
        noteBandWrites(context, client, granted, found, now)
        val passed = SentRecords.passNew(prefs(context), SENT, lines) { Focus.recordHealth(it) }
        check(passed.rejected == 0) { "не принято записей: ${passed.rejected}" }
        return found.problems
    }

    private fun noteBandWrites(context: Context, client: HealthConnectClient, granted: Set<String>, found: HealthReader.Found, now: Long) {
        val beats = if (HealthReader.heartRate in granted) {
            val lately = TimeRangeFilter.between(Instant.ofEpochMilli(now - BAND_BEATS_MS), Instant.ofEpochMilli(now))
            runCatching { runBlocking { HealthReader.readAll(client, HeartRateRecord::class, lately) } }.getOrDefault(emptyList())
        } else {
            emptyList()
        }
        val latest = (found.writers() + beats.asSequence().map { it.metadata })
            .filter { BandApp.isOne(it.dataOrigin.packageName) }
            .maxOfOrNull { it.lastModifiedTime.toEpochMilli() } ?: return
        if (latest > bandWrittenAt(context)) prefs(context).edit().putLong(BAND_WRITTEN, latest).apply()
    }

    private fun send(context: Context, usage: Boolean, zone: TimeZone, now: Long) {
        val since = Focus.eventsSince(now)
        val events = if (usage) UsageReader.readEvents(context, since, now) else ""
        Focus.collect(events, UsageReader.appInfoJson(context, events), zone.id, now)
        if (usage) {
            val today = UsageReader.readEvents(context, UsageReader.startOfDay(now), now)
            Focus.queue(today, UsageReader.appInfoJson(context, today), UsageReader.WINDOW_MS / 1000, now)
        }
        Focus.flush()
    }
}
