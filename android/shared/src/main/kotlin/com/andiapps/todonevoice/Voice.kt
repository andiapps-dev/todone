package com.andiapps.todonevoice

import android.content.Context
import java.util.UUID

/** What a voice add came to, in words fit for a person, and in numbers. */
class VoiceResult(val message: String, val added: Int, val queued: Int, val refused: Int, val id: String = "", val review: Boolean = false)

/** What trying the waiting items came to. */
class FlushResult(val sent: Int, val dropped: Int, val remaining: Int, val stuck: Outcome?)

/**
 * Adds what was said: sends the sentence, and keeps it in the [outbox] to try again if it cannot be sent
 * yet (no connection, server down, expired code). What was meant, and where it goes, is the server's job.
 * Waiting sentences always go before new ones, so order is kept. The actual sending and the "try again
 * later" scheduling are passed in, so this is plain logic.
 */
class VoiceAdder(
    private val outbox: Outbox,
    private val send: (PendingItem) -> AddResult,
    private val scheduleFlush: () -> Unit = {},
    private val newId: () -> String = { UUID.randomUUID().toString() },
    /** Told about everything that happens to a sentence (for the app's recent-activity list): kind, text, message. */
    private val record: (Kind, String, String) -> Unit = { _, _, _ -> },
    /** Told after every add or flush how many sentences are still waiting and why sending stopped (null: it is working). */
    private val onState: (waiting: Int, stuck: Outcome?) -> Unit = { _, _ -> },
    private val clock: () -> Long = System::currentTimeMillis,
) {
    enum class Kind { ADDED, QUEUED, SENT_LATER, REFUSED }

    /** Send what is waiting, oldest first, stopping at the first thing that cannot be sent right now. */
    fun flush(): FlushResult {
        var sent = 0
        var dropped = 0
        var stuck: Outcome? = null
        for (item in outbox.all()) {
            val r = send(item)
            when (r.outcome) {
                Outcome.ADDED -> { outbox.remove(item.id); sent++; record(Kind.SENT_LATER, item.text, r.message) }
                Outcome.REJECTED -> { outbox.remove(item.id); dropped++; record(Kind.REFUSED, item.text, r.message) }
                Outcome.RETRY, Outcome.AUTH -> { stuck = r.outcome; break }
            }
        }
        onState(outbox.size, stuck)
        return FlushResult(sent, dropped, outbox.size, stuck)
    }

    /** `id`: use this id for the sentence (the watch makes one, so a resend from either side is recognized). */
    fun add(spoken: String, defaultList: String, id: String? = null): VoiceResult {
        val text = spoken.trim()
        if (text.isEmpty()) return VoiceResult("There was nothing to add.", 0, 0, 0)

        val stuck = flush().stuck // older sentences first; if they are stuck, so are we
        val item = PendingItem(id ?: newId(), text, defaultList, clock())
        if (stuck != null) return queue(item, stuck)
        val r = send(item)
        return when (r.outcome) {
            Outcome.ADDED -> VoiceResult(r.message, 1, 0, 0, item.id, r.review).also { record(Kind.ADDED, text, r.message); onState(outbox.size, null) }
            Outcome.REJECTED -> VoiceResult("ToDone refused that: ${r.message}", 0, 0, 1).also { record(Kind.REFUSED, text, r.message) }
            Outcome.RETRY, Outcome.AUTH -> queue(item, r.outcome)
        }
    }

    private fun queue(item: PendingItem, why: Outcome): VoiceResult {
        outbox.add(listOf(item))
        scheduleFlush()
        val message = when (why) {
            Outcome.AUTH -> "The connection code no longer works: saved here until you set a new one."
            else -> "No connection: saved here, to be added when you're online."
        }
        record(Kind.QUEUED, item.text, message)
        onState(outbox.size, why)
        return VoiceResult(message, 0, 1, 0)
    }

    companion object {
        /** The real thing: the device's saved settings and waiting items, sending to ToDone, retrying in the background. */
        fun forContext(ctx: Context): VoiceAdder {
            val app = ctx.applicationContext
            return VoiceAdder(
                outbox = Outbox(PrefsStore(app)),
                send = { item ->
                    val saved = Prefs.load(app)
                    TodoneClient.say(saved, item.text, item.list, id = item.id)
                },
                scheduleFlush = { FlushWorker.schedule(app) },
                record = { kind, text, message -> History(PrefsStore(app, "todone_history")).add(kind, text, message) },
                onState = { _, stuck -> StuckNotifier.remember(app, stuck); StuckNotifier.update(app) },
            )
        }

        fun waiting(ctx: Context): Int = Outbox(PrefsStore(ctx.applicationContext)).size
    }
}
