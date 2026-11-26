package com.andiapps.todonevoice

import android.content.Context
import android.media.AudioManager
import android.media.ToneGenerator
import android.os.Handler
import android.os.Looper
import android.os.VibrationEffect
import android.os.Vibrator

/**
 * How a spoken sentence ended, told apart without looking: each has its own buzz, mark and sound. The web app uses
 * the same four (web/src/lib/cue.ts).
 *
 *   added   it is in the list              one short buzz
 *   review  look in "Needs review"         two long
 *   saved   kept, to be sent later         one long
 *   failed  not added                      three quick
 */
enum class Signal(val mark: String, val pattern: LongArray) {
    ADDED("✓", longArrayOf(0, 90)),
    REVIEW("⚠", longArrayOf(0, 350, 180, 350)),
    SAVED("⏳", longArrayOf(0, 650)),
    FAILED("✕", longArrayOf(0, 80, 100, 80, 100, 80));

    companion object {
        /** From what the phone sent; an older phone app sends only whether it has the sentence safe. */
        fun from(name: String?, ok: Boolean): Signal = values().firstOrNull { it.name == name } ?: if (ok) ADDED else FAILED
    }
}

/** What a voice add came to. Anything refused or empty has failed; waiting beats added, as nothing is in the list yet. */
val VoiceResult.signal: Signal
    get() = when {
        refused > 0 -> Signal.FAILED
        queued > 0 -> Signal.SAVED
        added == 0 -> Signal.FAILED
        review -> Signal.REVIEW
        else -> Signal.ADDED
    }

/** The buzz, and the sound if asked for. A device without a vibrator or speaker simply stays quiet. */
object Cues {
    fun play(ctx: Context, signal: Signal, sound: Boolean = false) {
        try {
            @Suppress("DEPRECATION")
            (ctx.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator)?.vibrate(VibrationEffect.createWaveform(signal.pattern, -1))
        } catch (e: Exception) {
            // no vibrator, or not allowed: the screen still says what happened
        }
        if (!sound) return
        try {
            val tones = ToneGenerator(AudioManager.STREAM_NOTIFICATION, 80)
            val tone = when (signal) {
                Signal.ADDED -> ToneGenerator.TONE_PROP_ACK
                Signal.REVIEW -> ToneGenerator.TONE_PROP_BEEP2
                Signal.SAVED -> ToneGenerator.TONE_PROP_PROMPT
                Signal.FAILED -> ToneGenerator.TONE_PROP_NACK
            }
            tones.startTone(tone, 400)
            Handler(Looper.getMainLooper()).postDelayed({ tones.release() }, 800)
        } catch (e: Exception) {
            // no tone generator to be had just now
        }
    }
}
