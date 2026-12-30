package dev.rychkov.motivator

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.PowerManager
import android.os.SystemClock

class ChatReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val app = context.applicationContext
        if (intent.action == SCREEN_ON && !awake(app)) {
            armForScreenOn(app)
            return
        }
        arm(app)
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
            PhoneJob.schedule(app)
        }
        val pending = goAsync()
        ChatAlerts.ask(app) { pending.finish() }
    }

    companion object {
        private const val TICK = "dev.rychkov.motivator.CHAT_TICK"
        private const val SCREEN_ON = "dev.rychkov.motivator.CHAT_SCREEN_ON"
        private const val EVERY_MS = 3L * 60 * 1000
        private const val SOON_MS = 5_000L

        fun arm(context: Context) {
            val at = SystemClock.elapsedRealtime() + EVERY_MS
            alarms(context).setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, signal(context, TICK))
            if (!awake(context)) armForScreenOn(context)
        }

        private fun armForScreenOn(context: Context) {
            val at = SystemClock.elapsedRealtime() + SOON_MS
            alarms(context).set(AlarmManager.ELAPSED_REALTIME, at, signal(context, SCREEN_ON))
        }

        private fun awake(context: Context) = context.getSystemService(PowerManager::class.java).isInteractive

        private fun alarms(context: Context) = context.getSystemService(AlarmManager::class.java)

        private fun signal(context: Context, action: String): PendingIntent = PendingIntent.getBroadcast(
            context,
            0,
            Intent(context, ChatReceiver::class.java).setAction(action),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }
}
