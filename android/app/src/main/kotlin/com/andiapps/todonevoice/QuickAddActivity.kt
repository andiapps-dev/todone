package com.andiapps.todonevoice

import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import kotlin.concurrent.thread

/** One tap: listen, add the task, say what happened, go away. */
class QuickAddActivity : ComponentActivity() {
    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null && !retried) {
            // Heard nothing (often the recognizer closed before you started talking): listen once more.
            retried = true
            listen()
        } else if (words == null) {
            Cues.play(applicationContext, Signal.FAILED)
            toast("Didn't catch that.")
            finish()
        } else {
            val cfg = Prefs.load(this)
            val adder = VoiceAdder.forContext(applicationContext)
            thread {
                val result = adder.add(words, cfg.list)
                runOnUiThread { Cues.play(applicationContext, result.signal); toast("${result.signal.mark} ${result.message}"); finish() }
            }
        }
    }

    private var retried = false

    private fun listen() {
        try { speak.launch(Speech.intent()) } catch (e: Exception) { toast("This phone has no speech recognizer."); finish() }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (!Prefs.load(this).ready) {
            toast("Set up ToDone Voice first.")
            startActivity(Intent(this, MainActivity::class.java))
            finish()
            return
        }
        listen()
    }

    private fun toast(t: String) = Toast.makeText(this, t, Toast.LENGTH_LONG).show()
}
