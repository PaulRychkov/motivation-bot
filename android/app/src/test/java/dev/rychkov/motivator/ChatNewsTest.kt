package dev.rychkov.motivator

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ChatNewsTest {
    private fun bot(id: String, at: Long, text: String = "сообщение $id", deleted: Boolean = false) =
        ChatMessage(id, true, text, at, deleted)

    private fun mine(id: String, at: Long) = ChatMessage(id, false, "мой ответ", at)

    private fun shown(verdict: NewsVerdict) = (verdict.step as NewsStep.Show).lines.map { it.text }

    @Test
    fun theFirstLookAfterInstallTellsNothingAndRemembersTheNewest() {
        val verdict = ChatNews.judge(listOf(bot("a", 10), mine("b", 20), bot("c", 30)), null)
        assertEquals(NewsStep.Keep, verdict.step)
        assertEquals(NewsMarks(30), verdict.marks)
    }

    @Test
    fun aMessageNewerThanTheSeenOneIsTold() {
        val verdict = ChatNews.judge(listOf(bot("a", 10), bot("b", 20)), NewsMarks(10))
        assertEquals(listOf("сообщение b"), shown(verdict))
        assertEquals(NewsMarks(10, listOf("b")), verdict.marks)
    }

    @Test
    fun theSameMessageIsNotToldTwice() {
        val first = ChatNews.judge(listOf(bot("a", 20)), NewsMarks(10))
        val again = ChatNews.judge(listOf(bot("a", 20)), first.marks)
        assertEquals(NewsStep.Keep, again.step)
    }

    @Test
    fun severalNewOnesComeAsOneListOfTheLatest() {
        val messages = (1..8).map { bot("m$it", 10L + it, "номер $it") }
        val verdict = ChatNews.judge(messages.reversed(), NewsMarks(10))
        assertEquals((3..8).map { "номер $it" }, shown(verdict))
        assertEquals(8, (verdict.step as NewsStep.Show).total)
    }

    @Test
    fun aLaterMessageBringsTheUnreadOnesWithIt() {
        val first = ChatNews.judge(listOf(bot("a", 20)), NewsMarks(10))
        val next = ChatNews.judge(listOf(bot("a", 20), bot("b", 30)), first.marks)
        assertEquals(listOf("сообщение a", "сообщение b"), shown(next))
    }

    @Test
    fun whatWasOnTheOpenChatIsNotTold() {
        val marks = ChatNews.seen(NewsMarks(10), 20)
        val verdict = ChatNews.judge(listOf(bot("a", 20)), marks)
        assertEquals(NewsStep.Keep, verdict.step)
    }

    @Test
    fun theSeenMarkNeverGoesBackAndAnEmptyPageChangesNothing() {
        assertEquals(NewsMarks(50), ChatNews.seen(NewsMarks(50), 20))
        assertEquals(NewsMarks(50), ChatNews.seen(NewsMarks(50), 0))
        assertEquals(NewsMarks(20), ChatNews.seen(null, 20))
        assertNull(ChatNews.seen(null, 0))
    }

    @Test
    fun hisOwnLaterMessageMeansHeHasSeenWhatCameBefore() {
        val verdict = ChatNews.judge(listOf(bot("a", 20), mine("b", 25)), NewsMarks(10))
        assertEquals(NewsStep.Keep, verdict.step)
        assertEquals(NewsMarks(25), verdict.marks)
    }

    @Test
    fun anEditedMessageIsNotToldAgain() {
        val first = ChatNews.judge(listOf(bot("a", 20, "отчёт")), NewsMarks(10))
        val edited = ChatNews.judge(listOf(bot("a", 20, "отчёт дополнен")), first.marks)
        assertEquals(NewsStep.Keep, edited.step)
    }

    @Test
    fun aDeletedMessageIsNotToldAndItsNoticeGoesAway() {
        assertEquals(NewsStep.Keep, ChatNews.judge(listOf(bot("a", 20, deleted = true)), NewsMarks(10)).step)
        val first = ChatNews.judge(listOf(bot("a", 20)), NewsMarks(10))
        val gone = ChatNews.judge(listOf(bot("a", 20, deleted = true)), first.marks)
        assertEquals(NewsStep.Clear, gone.step)
    }

    @Test
    fun aDeletedMessageLeavesTheNextList() {
        val first = ChatNews.judge(listOf(bot("a", 20)), NewsMarks(10))
        val next = ChatNews.judge(listOf(bot("a", 20, deleted = true), bot("b", 30)), first.marks)
        assertEquals(listOf("сообщение b"), shown(next))
    }

    @Test
    fun aSentFileIsNamedByItsCaptionAndFileNameWithoutTheKey() {
        val text = "Новая сборка чата\nhttps://example.org/chat/files/1f2e/chat-1.0.6.apk?key=0123456789abcdef0123456789abcdef"
        assertEquals("Новая сборка чата\nФайл: chat-1.0.6.apk", ChatNews.readable(bot("a", 1, text)))
    }

    @Test
    fun markupIsNotShownInTheNotice() {
        val text = "## План\n**Зал** в `18:00`, [программа](https://example.org/p)"
        assertEquals("План\nЗал в 18:00, программа", ChatNews.readable(bot("a", 1, text)))
    }

    @Test
    fun aVeryLongMessageIsCutAndAnEmptyOneIsNotTold() {
        assertEquals(ChatNews.LONGEST + 1, ChatNews.readable(bot("a", 1, "я".repeat(5000))).length)
        assertEquals(NewsStep.Keep, ChatNews.judge(listOf(bot("a", 20, "  ")), NewsMarks(10)).step)
        assertEquals("Фото", ChatNews.readable(ChatMessage("p", true, "", 1, pictures = 1)))
    }
}
