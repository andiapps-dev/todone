package com.andiapps.todonevoice

import android.content.Context
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** Where ToDone is and how to talk to it. Set on the phone, copied to the watch. */
data class Config(val server: String, val token: String, val list: String) {
    val ready: Boolean get() = server.isNotBlank() && token.isNotBlank()
}

/** The settings, kept in the app's private storage (on the phone, and a copy on the watch). */
object Prefs {
    private const val FILE = "todone"

    fun load(ctx: Context): Config {
        val p = ctx.getSharedPreferences(FILE, Context.MODE_PRIVATE)
        return Config(p.getString("server", "") ?: "", p.getString("token", "") ?: "", p.getString("list", "Inbox") ?: "Inbox")
    }

    fun save(ctx: Context, c: Config) {
        ctx.getSharedPreferences(FILE, Context.MODE_PRIVATE).edit()
            .putString("server", c.server).putString("token", c.token).putString("list", c.list).apply()
    }
}

/** What happened when we tried to add a task. `message` is fit to show a person. */
class AddResult(val ok: Boolean, val message: String, val listName: String = "", val taskId: String = "")

/**
 * Adds a task to ToDone through its capture API (POST /api/capture) with a personal
 * connection code. Blocking: call it off the main thread.
 */
object TodoneClient {
    fun addTask(cfg: Config, title: String, due: String? = null, notes: String? = null): AddResult {
        val clean = title.trim().replace(Regex("\\s+"), " ")
        if (clean.isEmpty()) return AddResult(false, "There was nothing to add.")
        if (!cfg.ready) return AddResult(false, "Not set up yet: enter the ToDone address and connection code.")
        val body = JSONObject()
            .put("title", clean)
            .put("newList", cfg.list.ifBlank { "Inbox" }) // an existing list of that name is reused
        if (!due.isNullOrBlank()) body.put("due", due)
        if (!notes.isNullOrBlank()) body.put("summary", notes)
        return try {
            val conn = URL(cfg.server.trimEnd('/') + "/api/capture").openConnection() as HttpURLConnection
            conn.requestMethod = "POST"
            conn.connectTimeout = 10_000
            conn.readTimeout = 15_000
            conn.doOutput = true
            conn.setRequestProperty("Authorization", "Bearer " + cfg.token.trim())
            conn.setRequestProperty("Content-Type", "application/json")
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            val code = conn.responseCode
            val text = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() } ?: ""
            val json = try { JSONObject(text) } catch (e: Exception) { JSONObject() }
            when {
                code in 200..299 -> AddResult(true, "Added “$clean” to ${json.optString("listName", cfg.list)}.", json.optString("listName"), json.optString("taskId"))
                code == 401 -> AddResult(false, "The connection code no longer works. Make a new one in ToDone.")
                else -> AddResult(false, json.optString("error").ifBlank { "ToDone said $code." })
            }
        } catch (e: IOException) {
            AddResult(false, "Can't reach ${cfg.server}. Are you connected?")
        }
    }
}
