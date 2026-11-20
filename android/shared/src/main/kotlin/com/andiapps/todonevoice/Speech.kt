package com.andiapps.todonevoice

import android.content.Intent
import android.os.Build
import android.speech.RecognizerIntent

/** The system's speech recognizer: it shows its own "listening" screen and returns the words. */
object Speech {
    fun intent(prompt: String = "What do you need to do?"): Intent {
        val i = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            .putExtra(RecognizerIntent.EXTRA_PROMPT, prompt)
        // Give people time: by default the recognizer gives up after about a second of silence, which is too
        // quick when launched from the lock screen (the screen is still waking and you are still thinking).
        // These are hints; the Google recognizer honours them on most versions.
        i.putExtra(RecognizerIntent.EXTRA_SPEECH_INPUT_COMPLETE_SILENCE_LENGTH_MILLIS, 3500L)
            .putExtra(RecognizerIntent.EXTRA_SPEECH_INPUT_POSSIBLY_COMPLETE_SILENCE_LENGTH_MILLIS, 3500L)
            .putExtra(RecognizerIntent.EXTRA_SPEECH_INPUT_MINIMUM_LENGTH_MILLIS, 5000L)
        // Ask for punctuation: without it "paper towel, toilet paper" arrives with no comma and cannot be told
        // from one item. Android 13+ recognizers can add commas and capitals; older ones ignore the request.
        if (Build.VERSION.SDK_INT >= 33) {
            i.putExtra(RecognizerIntent.EXTRA_ENABLE_FORMATTING, RecognizerIntent.FORMATTING_OPTIMIZE_QUALITY)
        }
        return i
    }

    /** The most likely transcription, or null if nothing was heard. */
    fun heard(data: Intent?): String? =
        data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.takeIf { it.isNotBlank() }
}
