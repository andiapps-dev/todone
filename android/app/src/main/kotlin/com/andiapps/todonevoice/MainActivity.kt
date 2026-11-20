package com.andiapps.todonevoice

import android.os.Bundle
import android.view.Gravity
import android.view.ViewGroup
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import kotlin.concurrent.thread

/** Settings (address, connection code, default list), a "say a task" button, and a status line. */
class MainActivity : ComponentActivity() {
    private lateinit var server: EditText
    private lateinit var token: EditText
    private lateinit var list: EditText
    private lateinit var status: TextView

    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null) say("Didn't catch that. Try again.") else add(words)
    }

    private fun field(hint: String, value: String): EditText =
        EditText(this).apply { this.hint = hint; setText(value); setSingleLine(); layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val saved = Prefs.load(this)
        val pad = (16 * resources.displayMetrics.density).toInt()
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(pad, pad, pad, pad) }

        fun label(t: String) = TextView(this).apply { text = t; textSize = 12f; setPadding(0, pad / 2, 0, 0) }
        server = field("https://todone.example.org", saved.server)
        token = field("tdn_…", saved.token)
        list = field("Inbox", saved.list)
        status = TextView(this).apply { textSize = 15f; setPadding(0, pad, 0, 0) }

        val save = Button(this).apply {
            text = "Save and send to watch"
            setOnClickListener {
                val c = current()
                Prefs.save(this@MainActivity, c)
                try { WearSync.push(this@MainActivity, c) } catch (e: Exception) { /* no watch paired */ }
                say("Saved. Settings sent to the watch.")
            }
        }
        val say = Button(this).apply {
            text = "🎤  Say a task"
            textSize = 20f
            setOnClickListener {
                Prefs.save(this@MainActivity, current())
                try { speak.launch(Speech.intent()) } catch (e: Exception) { say("This phone has no speech recognizer.") }
            }
        }

        val version = try { packageManager.getPackageInfo(packageName, 0).versionName } catch (e: Exception) { "?" }
        col.addView(TextView(this).apply { text = "ToDone Voice"; textSize = 22f })
        col.addView(TextView(this).apply { text = "Version $version: understands where things go, flags guesses for review, saves them while offline"; textSize = 12f })
        col.addView(TextView(this).apply { text = "In ToDone: account menu → Save links from Chrome → make a connection code."; textSize = 13f })
        col.addView(label("ToDone address")); col.addView(server)
        col.addView(label("Connection code")); col.addView(token)
        col.addView(label("Where things go when you do not say (made if it does not exist)")); col.addView(list)
        col.addView(save)
        col.addView(say, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, (96 * resources.displayMetrics.density).toInt()).apply { topMargin = pad })
        col.addView(TextView(this).apply {
            text = "Say what you want, for example:\n" +
                "• “Add milk, eggs and bread to groceries”\n" +
                "• “Add milk, eggs and bread to shoprite groceries” (goes under the Shoprite task)\n" +
                "Several items become several tasks. If it cannot tell where something belongs, it puts it in a “Needs review” " +
                "list with a note and a reminder 5 minutes later, rather than guess. With no connection, it waits on this phone and is sent later."
            textSize = 12f
            setPadding(0, pad / 2, 0, 0)
        })
        col.addView(status)
        setContentView(ScrollView(this).apply { addView(col) })
        // Anything saved while offline is sent now if we can, and the status line says what is still waiting.
        thread {
            val adder = VoiceAdder.forContext(applicationContext)
            if (VoiceAdder.waiting(this) > 0) adder.flush()
            val n = VoiceAdder.waiting(this)
            if (n > 0) say("$n item${if (n == 1) "" else "s"} waiting to send.")
        }
    }

    private fun current() = Config(server.text.toString().trim(), token.text.toString().trim(), list.text.toString().trim().ifBlank { "Inbox" })

    private fun say(t: String) = runOnUiThread { status.text = t }

    private fun add(words: String) {
        say("Adding “$words”…")
        val cfg = current()
        thread {
            val r = VoiceAdder.forContext(applicationContext).add(words, cfg.list)
            say(r.message + waitingNote())
        }
    }

    private fun waitingNote(): String = VoiceAdder.waiting(this).let { if (it > 0) "\n$it waiting to send." else "" }
}
