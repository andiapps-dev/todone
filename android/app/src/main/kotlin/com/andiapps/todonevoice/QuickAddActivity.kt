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
        if (words == null) {
            toast("Didn't catch that.")
            finish()
        } else {
            val cfg = Prefs.load(this)
            val adder = VoiceAdder.forContext(applicationContext)
            thread {
                val result = adder.add(words, cfg.list)
                runOnUiThread { toast(result.message); finish() }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (!Prefs.load(this).ready) {
            toast("Set up ToDone Voice first.")
            startActivity(Intent(this, MainActivity::class.java))
            finish()
            return
        }
        try { speak.launch(Speech.intent()) } catch (e: Exception) { toast("This phone has no speech recognizer."); finish() }
    }

    private fun toast(t: String) = Toast.makeText(this, t, Toast.LENGTH_LONG).show()
}
