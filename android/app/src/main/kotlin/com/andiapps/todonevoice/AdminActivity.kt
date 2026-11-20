package com.andiapps.todonevoice

import android.app.AlertDialog
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.text.InputType
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import kotlin.concurrent.thread

/** Admin: the connection (address, code, default list, test), the waiting list, recent activity, the watch, about. */
class AdminActivity : ComponentActivity() {
    private lateinit var content: LinearLayout
    private lateinit var server: EditText
    private lateinit var token: EditText
    private lateinit var list: EditText
    private lateinit var testResult: TextView

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(Ui.screen(this) { content = this })
        build()
    }

    private val history get() = History(PrefsStore(this, "todone_history"))

    private fun current() = Config(server.text.toString().trim(), token.text.toString().trim(), list.text.toString().trim().ifBlank { "Inbox" })

    private fun build() {
        val c = this
        val cfg = Prefs.load(c)
        content.removeAllViews()

        content.addView(Ui.row(c, 8).apply {
            addView(Ui.title(c, "Admin", 28f))
            addView(Ui.spacer(c))
            addView(Ui.pill(c, "Done", filled = false, heightDp = 40).apply { layoutParams = LinearLayout.LayoutParams(dp(c, 90), LinearLayout.LayoutParams.WRAP_CONTENT); setOnClickListener { finish() } })
        })

        // ---- Connection
        server = Ui.field(c, "https://todone.example.org", cfg.server)
        token = Ui.field(c, "Connection code (tdn_…)", cfg.token, secret = true)
        list = Ui.field(c, "Inbox", cfg.list)
        testResult = Ui.body(c, "").apply { setPadding(0, dp(c, 10), 0, 0) }
        content.addView(Ui.card(c).apply {
            addView(Ui.sectionLabel(c, "Connection"))
            addView(Ui.muted(c, "In ToDone: account menu → Save links & connect apps → make a connection code.").apply { setPadding(0, dp(c, 6), 0, 0) })
            addView(Ui.muted(c, "ToDone address").apply { setPadding(0, dp(c, 10), 0, 0) }); addView(server)
            addView(Ui.muted(c, "Connection code").apply { setPadding(0, dp(c, 10), 0, 0) }); addView(token)
            addView(Ui.chip(c, "Show code", themedColor(c, R.color.text_muted)).apply {
                var shown = false
                (layoutParams as? LinearLayout.LayoutParams) ?: run { layoutParams = Ui.matchWrap(c, 6).apply { width = LinearLayout.LayoutParams.WRAP_CONTENT } }
                setOnClickListener {
                    shown = !shown
                    text = if (shown) "Hide code" else "Show code"
                    token.inputType = InputType.TYPE_CLASS_TEXT or if (shown) InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD else InputType.TYPE_TEXT_VARIATION_PASSWORD
                    token.setSelection(token.text.length)
                }
            })
            addView(Ui.muted(c, "Where things go when you don't say (made if it doesn't exist)").apply { setPadding(0, dp(c, 10), 0, 0) }); addView(list)
            addView(Ui.pill(c, "Save").apply { setOnClickListener { save() } })
            addView(Ui.pill(c, "Test connection", filled = false).apply { setOnClickListener { test() } })
            addView(testResult)
        })

        // ---- Waiting
        val waiting = Outbox(PrefsStore(c)).all()
        content.addView(Ui.card(c).apply {
            addView(Ui.sectionLabel(c, "Waiting to send"))
            if (waiting.isEmpty()) addView(Ui.body(c, "Nothing is waiting. Everything you said has reached ToDone.").apply { setPadding(0, dp(c, 8), 0, 0) })
            else {
                waiting.forEach { addView(Ui.title(c, it.text, 15f).apply { setPadding(0, dp(c, 10), 0, 0); setTypeface(null, android.graphics.Typeface.NORMAL) }) }
                addView(Ui.pill(c, "Send now").apply { setOnClickListener { sendNow() } })
                addView(Ui.pill(c, "Discard all", filled = false).apply { setOnClickListener { confirmDiscard(waiting.size) } })
            }
        })

        // ---- Recent activity
        val entries = history.all()
        content.addView(Ui.card(c).apply {
            addView(Ui.sectionLabel(c, "Recent activity"))
            if (entries.isEmpty()) addView(Ui.body(c, "Nothing yet.").apply { setPadding(0, dp(c, 8), 0, 0) })
            else {
                entries.forEach { addView(entryRow(c, it)) }
                addView(Ui.pill(c, "Clear history", filled = false, heightDp = 40).apply { setOnClickListener { history.clear(); build() } })
            }
        })

        // ---- Watch
        content.addView(Ui.card(c).apply {
            addView(Ui.sectionLabel(c, "Watch"))
            addView(Ui.body(c, "The watch has no network. It sends what you say to this phone over Bluetooth, and this app adds it to ToDone, even when the app is closed. Keep the watch connected, and don't restrict this app's battery use.").apply { setPadding(0, dp(c, 8), 0, 0) })
            addView(Ui.pill(c, "App settings (battery, permissions)", filled = false).apply {
                setOnClickListener { startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName"))) }
            })
        })

        // ---- About
        val version = try { packageManager.getPackageInfo(packageName, 0).versionName } catch (e: Exception) { "?" }
        content.addView(Ui.card(c).apply {
            addView(Ui.sectionLabel(c, "About"))
            addView(Ui.body(c, "ToDone Voice $version").apply { setPadding(0, dp(c, 8), 0, 0) })
            addView(Ui.muted(c, normalizeServer(cfg.server) ?: "No server set"))
        })
    }

    private fun save(): Config? {
        val raw = current()
        val url = normalizeServer(raw.server)
        if (raw.server.isNotBlank() && url == null) { show("That address doesn't look right. Use something like https://todone.example.org", false); return null }
        val cfg = raw.copy(server = url ?: "")
        Prefs.save(this, cfg)
        server.setText(cfg.server)
        show("Saved.", true)
        return cfg
    }

    private fun test() {
        val cfg = save() ?: return
        show("Testing…", true)
        thread {
            val r = TodoneClient.check(cfg)
            runOnUiThread { show(r.message, r.ok) }
        }
    }

    private fun sendNow() {
        show("Sending…", true)
        thread {
            val r = VoiceAdder.forContext(applicationContext).flush()
            runOnUiThread { build(); show(if (r.remaining == 0) "All sent." else "${r.remaining} still waiting: ${if (r.stuck == Outcome.AUTH) "the connection code isn't accepted." else "can't reach ToDone."}", r.remaining == 0) }
        }
    }

    private fun confirmDiscard(n: Int) {
        AlertDialog.Builder(this).setTitle("Discard $n waiting item${if (n == 1) "" else "s"}?")
            .setMessage("They have not reached ToDone and will be lost.")
            .setPositiveButton("Discard") { _, _ ->
                val box = Outbox(PrefsStore(this))
                box.all().forEach { box.remove(it.id) }
                build()
            }.setNegativeButton("Keep", null).show()
    }

    private fun show(t: String, good: Boolean) {
        testResult.text = t
        testResult.setTextColor(themedColor(this, if (good) R.color.text_secondary else R.color.error_text))
    }
}
