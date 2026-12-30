package dev.rychkov.motivator

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.PowerManager
import android.util.Log
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import java.time.OffsetDateTime
import java.util.concurrent.Executors

object ChatAlerts {
    const val LATEST = "latest"
    private const val CHANNEL = "bot_messages"
    private const val NOTICE = 100
    private const val PREFS = "chat_news"
    private const val SEEN_AT = "seen_at"
    private const val SHOWN = "shown"
    private const val FETCHED = 10
    private const val PATIENCE_MS = 4_000

    @Volatile
    private var onScreen = false
    private val worker = Executors.newSingleThreadExecutor()

    @Synchronized
    fun opened(context: Context) {
        onScreen = true
        manager(context).cancel(NOTICE)
    }

    fun closed() {
        onScreen = false
    }

    fun ask(context: Context, done: () -> Unit = {}) {
        val app = context.applicationContext
        worker.execute {
            if (!onScreen) {
                runCatching { tell(app, fetch(marks(app)?.seenAt)) }
                    .onFailure { Log.w("ChatAlerts", "новые сообщения не спрошены: ${it.javaClass.simpleName}") }
            }
            done()
        }
    }

    @Synchronized
    fun seen(context: Context, at: Long) {
        ChatNews.seen(marks(context), at)?.let { keep(context, it) }
    }

    fun allowed(context: Context): Boolean {
        val manager = manager(context)
        return manager.areNotificationsEnabled() &&
            manager.getNotificationChannel(CHANNEL).importance != NotificationManager.IMPORTANCE_NONE
    }

    fun unrestricted(context: Context): Boolean =
        context.getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(context.packageName)

    @Synchronized
    private fun tell(context: Context, messages: List<ChatMessage>) {
        if (onScreen) return
        val verdict = ChatNews.judge(messages, marks(context))
        when (val step = verdict.step) {
            NewsStep.Keep -> Unit
            NewsStep.Clear -> manager(context).cancel(NOTICE)
            is NewsStep.Show -> {
                if (!allowed(context)) return
                manager(context).notify(NOTICE, notice(context, step))
            }
        }
        keep(context, verdict.marks)
    }

    private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun marks(context: Context): NewsMarks? {
        val prefs = prefs(context)
        if (!prefs.contains(SEEN_AT)) return null
        val shown = prefs.getString(SHOWN, "").orEmpty().split(' ').filter { it.isNotEmpty() }
        return NewsMarks(prefs.getLong(SEEN_AT, 0L), shown)
    }

    private fun keep(context: Context, marks: NewsMarks) {
        prefs(context).edit().putLong(SEEN_AT, marks.seenAt).putString(SHOWN, marks.shown.joinToString(" ")).apply()
    }

    private fun fetch(since: Long?): List<ChatMessage> {
        val from = since?.let { "&from=" + Uri.encode(Instant.ofEpochMilli(it).toString()) }.orEmpty()
        val address = "${BuildConfig.CHAT_URL.trimEnd('/')}/api/threads/dialog?limit=$FETCHED$from"
        val connection = URL(address).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = PATIENCE_MS
            connection.readTimeout = PATIENCE_MS
            connection.setRequestProperty("Authorization", "Bearer ${BuildConfig.CHAT_TOKEN}")
            check(connection.responseCode == HttpURLConnection.HTTP_OK) { "HTTP ${connection.responseCode}" }
            val page = JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
            val messages = page.getJSONArray("messages")
            return (0 until messages.length()).map { message(messages.getJSONObject(it)) }
        } finally {
            connection.disconnect()
        }
    }

    private fun message(json: JSONObject) = ChatMessage(
        id = json.getString("id"),
        fromBot = json.getString("role") == "assistant",
        text = if (json.isNull("content")) "" else json.getString("content"),
        at = OffsetDateTime.parse(json.getString("created_at")).toInstant().toEpochMilli(),
        deleted = !json.isNull("deleted_at"),
        pictures = json.optJSONArray("attachments")?.length() ?: 0,
    )

    private fun manager(context: Context): NotificationManager {
        val manager = context.getSystemService(NotificationManager::class.java)
        val name = context.getString(R.string.bot_channel)
        val channel = NotificationChannel(CHANNEL, name, NotificationManager.IMPORTANCE_HIGH)
        channel.enableVibration(true)
        channel.lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        manager.createNotificationChannel(channel)
        return manager
    }

    private fun notice(context: Context, news: NewsStep.Show): Notification {
        val latest = news.lines.last()
        val style = if (news.lines.size == 1) Notification.BigTextStyle().bigText(latest.text) else conversation(context, news.lines)
        return Notification.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_notice)
            .setColor(context.getColor(R.color.accent))
            .setContentTitle(context.getString(R.string.bot_name))
            .setContentText(latest.text)
            .setStyle(style)
            .setWhen(latest.at)
            .setShowWhen(true)
            .setNumber(news.total)
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setAutoCancel(true)
            .setContentIntent(latestInChat(context))
            .build()
    }

    @Suppress("DEPRECATION")
    private fun conversation(context: Context, lines: List<NewsLine>): Notification.MessagingStyle {
        val style = Notification.MessagingStyle(context.getString(R.string.me))
        val bot = context.getString(R.string.bot_name)
        lines.forEach { style.addMessage(it.text, it.at, bot) }
        return style
    }

    private fun latestInChat(context: Context): PendingIntent {
        val chat = Intent(context, MainActivity::class.java)
            .putExtra(LATEST, true)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(context, 0, chat, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }
}
