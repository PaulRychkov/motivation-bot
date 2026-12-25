package dev.rychkov.motivator

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.util.Log

object FocusCollector {
    private const val PACKAGE = "dev.rychkov.phonefocus"
    private const val SERVICE = "dev.rychkov.phonefocus.SamplerService"
    private const val RECEIVER = "dev.rychkov.phonefocus.CollectorReceiver"
    private const val ACTION = "dev.rychkov.phonefocus.ENSURE"
    private const val EVERY_MS = 5L * 60 * 1000
    private var askedAt = 0L

    @Synchronized
    fun ensure(context: Context) {
        val now = SystemClock.elapsedRealtime()
        if (askedAt != 0L && now - askedAt < EVERY_MS) return
        askedAt = now
        try {
            if (context.packageManager.getLaunchIntentForPackage(PACKAGE) == null) return
            try {
                context.startForegroundService(Intent(ACTION).setComponent(ComponentName(PACKAGE, SERVICE)))
            } catch (e: IllegalStateException) {
                context.sendBroadcast(
                    Intent(ACTION).setComponent(ComponentName(PACKAGE, RECEIVER)).addFlags(Intent.FLAG_INCLUDE_STOPPED_PACKAGES),
                )
            }
        } catch (e: Exception) {
            Log.w("FocusCollector", "Focus не поднят: ${e.javaClass.simpleName}: ${e.message}")
        }
    }
}
