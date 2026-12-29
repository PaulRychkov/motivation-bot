package dev.rychkov.motivator

import android.content.Context
import android.provider.Settings
import android.util.Log
import dev.rychkov.collect.BandApp
import focus.Focus
import org.json.JSONObject
import java.util.Calendar
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

object BandFetch {
    private const val OPEN_MS = 90L * 1000
    private const val COLLECT_LIMIT_S = 60L
    private const val DAY_STARTS_HOUR = 5

    fun wanted(context: Context) = BandApp.find(context) != null

    fun allowed(context: Context) = Settings.canDrawOverlays(context)

    fun run(context: Context, done: () -> Unit) {
        thread {
            runCatching { fetch(context.applicationContext) }
                .onFailure { Log.w("BandFetch", "Mi Fitness не открыт", it) }
            done()
        }
    }

    private fun fetch(context: Context) {
        val prefs = PhoneCollector.prefs(context)
        val now = System.currentTimeMillis()
        val written = PhoneCollector.bandWrittenAt(context)
        val facts = BandApp.facts(context, prefs, now, if (BandApp.inUse(context)) "cycle" else "screen_off")
            .put("woke", BandApp.unlockedSince(context, dayStart(now)))
            .put("written", written)
            .put("running", PhoneCollector.granted(context).containsAll(PhoneCollector.needed(context)))
            .put("option", true)
            .put("allowed", allowed(context))
        val verdict = JSONObject(Focus.judgeBandSync(facts.toString()))
        val attempts = verdict.optJSONArray("attempts") ?: return
        BandApp.keep(prefs, attempts)
        if (!verdict.optBoolean("try")) return
        val name = BandApp.find(context) ?: return
        val launch = BandApp.launch(context, name) ?: return
        val attempt = JSONObject()
            .put("at", now)
            .put("window", verdict.optString("window"))
            .put("result", "")
            .put("before", written)
        BandApp.keep(prefs, attempts.put(attempt))
        val opened = runCatching { context.startActivity(launch) }.isSuccess
        Log.i("BandFetch", "открываю $name: $opened")
        if (opened) {
            Thread.sleep(OPEN_MS)
            if (!BandApp.inUse(context)) BandApp.goHome(context)
            val collected = CountDownLatch(1)
            PhoneCollector.collect(context, force = true, background = true) { collected.countDown() }
            collected.await(COLLECT_LIMIT_S, TimeUnit.SECONDS)
        }
        val seen = BandApp.lastSeen(context, name, now) > 0L
        val result = Focus.bandOutcome(written, PhoneCollector.bandWrittenAt(context), seen, !opened)
        attempt.put("result", result).put("refused", !opened)
        BandApp.keep(prefs, attempts)
        Log.i("BandFetch", "после открытия: $result")
    }

    private fun dayStart(now: Long) = Calendar.getInstance().run {
        timeInMillis = now
        set(Calendar.HOUR_OF_DAY, DAY_STARTS_HOUR)
        set(Calendar.MINUTE, 0)
        set(Calendar.SECOND, 0)
        set(Calendar.MILLISECOND, 0)
        timeInMillis
    }
}
