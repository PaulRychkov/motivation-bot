package dev.rychkov.motivator

data class ChatMessage(
    val id: String,
    val fromBot: Boolean,
    val text: String,
    val at: Long,
    val deleted: Boolean = false,
    val pictures: Int = 0,
)

data class NewsMarks(val seenAt: Long, val shown: List<String> = emptyList())

data class NewsLine(val text: String, val at: Long)

sealed interface NewsStep {
    object Keep : NewsStep
    object Clear : NewsStep
    data class Show(val lines: List<NewsLine>, val total: Int) : NewsStep
}

data class NewsVerdict(val step: NewsStep, val marks: NewsMarks)

object ChatNews {
    const val LINES = 6
    const val LONGEST = 1000
    private const val REMEMBERED = 100

    private val fileLink = Regex("""https?://\S+?/files/[^/\s]+/([^/?\s]+)\?key=[0-9a-f]+""")
    private val namedLink = Regex("""\[([^\]\n]+)]\(https?://[^)\s]+\)""")
    private val bold = Regex("""\*\*([^*\n]+)\*\*""")
    private val code = Regex("""`([^`\n]+)`""")
    private val heading = Regex("""(?m)^#{1,3}\s+""")
    private val gaps = Regex("""\n{3,}""")

    fun judge(messages: List<ChatMessage>, marks: NewsMarks?): NewsVerdict {
        if (marks == null) return NewsVerdict(NewsStep.Keep, NewsMarks(messages.maxOfOrNull { it.at } ?: 1L))
        val answeredAt = messages.filterNot { it.fromBot }.maxOfOrNull { it.at } ?: 0L
        val seenAt = maxOf(marks.seenAt, answeredAt)
        val unseen = messages
            .filter { it.fromBot && !it.deleted && it.at > seenAt && readable(it).isNotEmpty() }
            .sortedBy { it.at }
        if (unseen.isEmpty()) {
            val step = if (marks.shown.isEmpty()) NewsStep.Keep else NewsStep.Clear
            return NewsVerdict(step, NewsMarks(seenAt))
        }
        if (unseen.all { it.id in marks.shown }) return NewsVerdict(NewsStep.Keep, NewsMarks(seenAt, marks.shown))
        val lines = unseen.takeLast(LINES).map { NewsLine(readable(it), it.at) }
        val shown = (marks.shown + unseen.map { it.id }).distinct().takeLast(REMEMBERED)
        return NewsVerdict(NewsStep.Show(lines, unseen.size), NewsMarks(seenAt, shown))
    }

    fun seen(marks: NewsMarks?, at: Long): NewsMarks? =
        if (at <= 0L) marks else NewsMarks(maxOf(marks?.seenAt ?: 0L, at), marks?.shown.orEmpty())

    fun readable(message: ChatMessage): String {
        val plain = message.text
            .replace(fileLink) { "Файл: ${it.groupValues[1]}" }
            .replace(namedLink, "$1")
            .replace(bold, "$1")
            .replace(code, "$1")
            .replace(heading, "")
            .replace(gaps, "\n\n")
            .trim()
        val told = plain.ifEmpty { if (message.pictures > 0) "Фото" else "" }
        return if (told.length > LONGEST) told.take(LONGEST).trimEnd() + "…" else told
    }
}
