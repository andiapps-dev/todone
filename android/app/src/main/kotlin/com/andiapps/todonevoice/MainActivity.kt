package com.andiapps.todonevoice

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.view.Gravity
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import kotlin.concurrent.thread

/** Home: say a task, open ToDone itself, see what just happened. Setup and the waiting list are in Admin. */
class MainActivity : ComponentActivity() {
    private lateinit var content: LinearLayout

    private val speak = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = Speech.heard(r.data)
        if (words == null) { last = "Didn't catch that. Try again."; render() } else add(words)
    }

    private var last = ""
    private var lastId = "" // the sentence just added (for Undo); empty when there is nothing to take back
    private val notifyPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(Ui.screen(this) { content = this })
        // To warn when something could not be sent for a long time. Android asks once; "no" is respected.
        if (android.os.Build.VERSION.SDK_INT >= 33 && checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            notifyPermission.launch(android.Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    override fun onResume() {
        super.onResume()
        render()
        // Anything saved while offline is sent now if we can.
        thread {
            val adder = VoiceAdder.forContext(applicationContext)
            if (VoiceAdder.waiting(this) > 0) { adder.flush(); runOnUiThread { render() } }
        }
    }

    private fun render() {
        val cfg = Prefs.load(this)
        val waiting = VoiceAdder.waiting(this)
        content.removeAllViews()

        // Header
        content.addView(Ui.row(this, 8).apply {
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.VERTICAL
                addView(Ui.title(this@MainActivity, "ToDone", 28f))
                addView(Ui.muted(this@MainActivity, "Add tasks by voice · v${versionName()}"))
            })
            addView(Ui.spacer(this@MainActivity))
            addView(
                when {
                    !cfg.ready -> Ui.chip(this@MainActivity, "Set up needed", themedColor(this@MainActivity, R.color.warn))
                    waiting > 0 -> Ui.chip(this@MainActivity, "$waiting waiting", themedColor(this@MainActivity, R.color.warn))
                    else -> Ui.chip(this@MainActivity, "Ready", themedColor(this@MainActivity, R.color.accent))
                },
            )
        })

        // Say a task
        content.addView(Ui.card(this, accent = true).apply {
            addView(Ui.sectionLabel(this@MainActivity, "Say a task"))
            addView(Ui.pill(this@MainActivity, "🎤  Tap and speak", heightDp = 72).apply {
                setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 20f)
                setOnClickListener {
                    if (!cfg.ready) { toast("Set up the connection in Admin first."); return@setOnClickListener }
                    try { speak.launch(Speech.intent()) } catch (e: Exception) { toast("This phone has no speech recognizer.") }
                }
            })
            if (last.isNotBlank()) addView(Ui.body(this@MainActivity, last).apply { setPadding(0, dp(this@MainActivity, 12), 0, 0) })
            if (lastId.isNotBlank()) addView(Ui.pill(this@MainActivity, "Undo", filled = false, heightDp = 40).apply { setOnClickListener { undo(lastId) } })
        })

        // Open the web app
        content.addView(Ui.pill(this, "Open ToDone", filled = false).apply {
            layoutParams = Ui.matchWrap(this@MainActivity, 14)
            setOnClickListener { openWebApp(cfg) }
        })

        // Recent
        val recent = History(PrefsStore(this, "todone_history")).all().take(4)
        if (recent.isNotEmpty()) content.addView(Ui.card(this).apply {
            addView(Ui.sectionLabel(this@MainActivity, "Recent"))
            recent.forEach { addView(entryView(it)) }
            addView(Ui.pill(this@MainActivity, "All activity", filled = false, heightDp = 40).apply { setOnClickListener { openAdmin() } })
        })

        // Examples
        content.addView(Ui.card(this).apply {
            addView(Ui.sectionLabel(this@MainActivity, "What you can say"))
            listOf(
                "“Add milk, eggs and bread to groceries”",
                "“Add milk and eggs to shoprite groceries” — goes under the Shoprite task",
                "“Add call mom on friday at 9 AM” — due Friday, reminder at 9",
                "“Add check the oven tonight at 6 PM”",
            ).forEach { addView(Ui.body(this@MainActivity, "• $it", 13f).apply { setPadding(0, dp(this@MainActivity, 8), 0, 0) }) }
            addView(Ui.muted(this@MainActivity, "If it can't tell where something belongs, it goes in your Inbox under “To review” with a reminder 5 minutes later. Nothing is guessed.").apply { setPadding(0, dp(this@MainActivity, 12), 0, 0) })
        })

        content.addView(Ui.pill(this, "Admin", filled = false).apply {
            layoutParams = Ui.matchWrap(this@MainActivity, 14)
            setOnClickListener { openAdmin() }
        })
    }

    private fun entryView(e: HistoryEntry) = entryRow(this, e)

    private fun versionName(): String = try { packageManager.getPackageInfo(packageName, 0).versionName ?: "?" } catch (e: Exception) { "?" }

    private fun openAdmin() = startActivity(Intent(this, AdminActivity::class.java))

    /** Opens ToDone in the browser, or in the installed web app (Chrome hands the link to it). */
    private fun openWebApp(cfg: Config) {
        val url = normalizeServer(cfg.server)
        if (url == null) { toast("Set the ToDone address in Admin first."); return }
        try { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addCategory(Intent.CATEGORY_BROWSABLE)) }
        catch (e: ActivityNotFoundException) { toast("No browser to open it in.") }
    }

    private fun add(words: String) {
        last = "Adding “$words”…"
        lastId = ""
        render()
        val cfg = Prefs.load(this)
        thread {
            val r = VoiceAdder.forContext(applicationContext).add(words, cfg.list)
            runOnUiThread { Cues.play(applicationContext, r.signal); last = "${r.signal.mark} ${r.message}"; lastId = if (r.added > 0) r.id else ""; render() }
        }
    }

    /** Heard it wrong: take back what that sentence added. */
    private fun undo(id: String) {
        val cfg = Prefs.load(this)
        lastId = ""
        last = "Taking that back…"
        render()
        thread {
            val r = TodoneClient.undo(cfg, id)
            runOnUiThread { last = r.message; render() }
        }
    }

    private fun toast(t: String) = Toast.makeText(this, t, Toast.LENGTH_LONG).show()
}

/** One line of recent activity: a coloured label, what was said, and what happened. Shared by Home and Admin. */
fun entryRow(c: android.content.Context, e: HistoryEntry): LinearLayout = LinearLayout(c).apply {
    orientation = LinearLayout.VERTICAL
    layoutParams = Ui.matchWrap(c, 12)
    val (label, color) = when (e.kind) {
        VoiceAdder.Kind.ADDED -> "Added" to R.color.accent
        VoiceAdder.Kind.SENT_LATER -> "Sent later" to R.color.accent
        VoiceAdder.Kind.QUEUED -> "Waiting" to R.color.warn
        VoiceAdder.Kind.REFUSED -> "Refused" to R.color.error_text
    }
    addView(Ui.row(c, 0).apply {
        addView(Ui.chip(c, label, themedColor(c, color)))
        addView(Ui.muted(c, "  " + android.text.format.DateUtils.getRelativeTimeSpanString(e.at, System.currentTimeMillis(), android.text.format.DateUtils.MINUTE_IN_MILLIS), 12f))
    })
    addView(Ui.title(c, e.text, 15f).apply { setPadding(0, dp(c, 6), 0, 0); setTypeface(null, android.graphics.Typeface.NORMAL) })
    if (e.message.isNotBlank() && e.message != e.text) addView(Ui.muted(c, e.message, 12f))
}
