package com.andiapps.todonevoice

import android.content.Context
import java.util.UUID

/** What a voice add came to, in words fit for a person, and in numbers. */
class VoiceResult(val message: String, val added: Int, val queued: Int, val refused: Int)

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
) {
    /** Send what is waiting, oldest first, stopping at the first thing that cannot be sent right now. */
    fun flush(): FlushResult {
        var sent = 0
        var dropped = 0
        var stuck: Outcome? = null
        for (item in outbox.all()) {
            val r = send(item)
            when (r.outcome) {
                Outcome.ADDED -> { outbox.remove(item.id); sent++ }
                Outcome.REJECTED -> { outbox.remove(item.id); dropped++ }
                Outcome.RETRY, Outcome.AUTH -> { stuck = r.outcome; break }
            }
        }
        return FlushResult(sent, dropped, outbox.size, stuck)
    }

    fun add(spoken: String, defaultList: String): VoiceResult {
        val text = spoken.trim()
        if (text.isEmpty()) return VoiceResult("There was nothing to add.", 0, 0, 0)

        val stuck = flush().stuck // older sentences first; if they are stuck, so are we
        val item = PendingItem(newId(), text, defaultList)
        if (stuck != null) return queue(item, stuck)
        val r = send(item)
        return when (r.outcome) {
            Outcome.ADDED -> VoiceResult(r.message, 1, 0, 0)
            Outcome.REJECTED -> VoiceResult("ToDone refused that: ${r.message}", 0, 0, 1)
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
            )
        }

        fun waiting(ctx: Context): Int = Outbox(PrefsStore(ctx.applicationContext)).size
    }
}
