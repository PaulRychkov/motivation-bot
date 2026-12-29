package dev.rychkov.motivator

import android.content.Context
import android.os.Build
import android.util.Log
import androidx.health.connect.client.HealthConnectClient
import dev.rychkov.collect.HealthReader
import dev.rychkov.collect.SentRecords
import dev.rychkov.collect.UsageReader
import focus.Focus
import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import java.io.File
import java.util.TimeZone
import java.util.concurrent.Executors

object PhoneCollector {
    private const val PREFS = "phone"
    private const val SENT = "health_sent"
    private const val HEALTH_FAILED = "health_failed"
    private const val SEND_FAILED = "send_failed"
    private const val PROBLEM = "problem"
    private const val SENT_AT = "sent_at"
    private const val EVERY_MS = 60_000L

    val healthNeeded = setOf(HealthReader.sleep, HealthReader.exercise)
    val healthWanted = healthNeeded + HealthReader.heartRate + HealthReader.totalCalories +
        HealthReader.activeCalories + HealthReader.bodyPermissions

    private val worker = Executors.newSingleThreadExecutor()
    private var ranAt = 0L
    private var ranWith = ""

    fun healthAvailable(context: Context) =
        HealthConnectClient.getSdkStatus(context) == HealthConnectClient.SDK_AVAILABLE

    fun granted(context: Context): Set<String> {
        if (!healthAvailable(context)) return emptySet()
        return runCatching {
            runBlocking { HealthConnectClient.getOrCreate(context).permissionController.getGrantedPermissions() }
        }.getOrDefault(emptySet())
    }

    fun state(context: Context): String {
        val prefs = prefs(context)
        return JSONObject()
            .put("health", healthState(context, granted(context), prefs.getBoolean(HEALTH_FAILED, false)))
            .put("usage", usageState(UsageReader.hasAccess(context), prefs.getBoolean(SEND_FAILED, false)))
            .put("error", prefs.getString(PROBLEM, ""))
            .put("sent_at", prefs.getLong(SENT_AT, 0L))
            .toString()
    }

    fun collect(context: Context, force: Boolean, done: () -> Unit) {
        val app = context.applicationContext
        worker.execute {
            val now = System.currentTimeMillis()
            val access = "${granted(app).size} ${UsageReader.hasAccess(app)}"
            if (force || access != ranWith || now - ranAt >= EVERY_MS) {
                ranAt = now
                ranWith = access
                runCatching { run(app, now) }.onFailure {
                    Log.w("PhoneCollector", "данные телефона не собраны", it)
                    prefs(app).edit().putBoolean(SEND_FAILED, true).putString(PROBLEM, describe(it)).apply()
                }
            }
            done()
        }
    }

    private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun healthState(context: Context, granted: Set<String>, failed: Boolean) = when {
        !healthAvailable(context) -> "unavailable"
        !granted.containsAll(healthNeeded) -> "ask"
        failed -> "failed"
        else -> "ok"
    }

    private fun usageState(access: Boolean, failed: Boolean) = when {
        !access -> "ask"
        failed -> "failed"
        else -> "ok"
    }

    private fun describe(problem: Throwable) = "${problem.javaClass.simpleName}: ${problem.message ?: ""}".take(300)

    private fun run(context: Context, now: Long) {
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
        val health = runCatching { recordHealth(context, granted, now) }
            .onSuccess { problems += it }
            .onFailure { problems += describe(it) }
        val usage = UsageReader.hasAccess(context)
        val sending = runCatching { send(context, usage, zone, now) }.onFailure { problems += describe(it) }
        val report = runCatching {
            Focus.chatSync(
                BuildConfig.VERSION_NAME,
                healthState(context, granted, health.isFailure || sending.isFailure),
                usageState(usage, sending.isFailure),
                problems.joinToString("; ").take(300),
                now,
            )
        }.onFailure { problems += describe(it) }
        val sendFailed = sending.isFailure || report.isFailure
        val edit = prefs(context).edit()
            .putBoolean(HEALTH_FAILED, health.isFailure)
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
        val passed = SentRecords.passNew(prefs(context), SENT, lines) { Focus.recordHealth(it) }
        check(passed.rejected == 0) { "не принято записей: ${passed.rejected}" }
        return found.problems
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
