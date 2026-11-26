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

/** The address as people type it ("todone.example.org", trailing slash, spaces) made into a usable one, or null. */
fun normalizeServer(raw: String): String? {
    var s = raw.trim().trimEnd('/')
    if (s.isEmpty() || s.any { it.isWhitespace() }) return null
    if (!s.contains("://")) s = "https://$s"
    val u = try { URL(s) } catch (e: Exception) { return null }
    if ((u.protocol != "https" && u.protocol != "http") || u.host.isNullOrBlank() || u.userInfo != null) return null
    return s
}

/** How an attempt to add a task ended. */
enum class Outcome {
    /** The server has it (added now, or already had it from an earlier try). */
    ADDED,
    /** No connection or the server is unwell: keep the item and try again later. */
    RETRY,
    /** The connection code no longer works: keep the item until a new one is set. */
    AUTH,
    /** The server refused this item for good: do not keep it. */
    REJECTED,
}

/** What happened when we tried to add a task. `message` is fit to show a person. */
class AddResult(
    val outcome: Outcome,
    val message: String,
    val listName: String = "",
    val taskId: String = "",
    /** The server was not sure, and has filed a note in "Needs review". */
    val review: Boolean = false,
) {
    val ok: Boolean get() = outcome == Outcome.ADDED
}

/**
 * Sends a sentence to ToDone (POST /api/capture/say) with a personal connection code. The server works
 * out the items and which list or task they belong to, never guessing: anything uncertain is put in a
 * "Needs review" list with a note and a reminder. Blocking: call it off the main thread.
 */
object TodoneClient {
    /**
     * `id` makes a retry safe: the same id sent twice adds one set of tasks (the server answers the second
     * with the first). Pass one whenever the sentence might be sent more than once.
     */
    fun say(cfg: Config, text: String, defaultList: String, id: String? = null): AddResult {
        val clean = text.trim().replace(Regex("\\s+"), " ")
        if (clean.isEmpty()) return AddResult(Outcome.REJECTED, "There was nothing to add.")
        if (!cfg.ready) return AddResult(Outcome.AUTH, "Not set up yet: enter the ToDone address and connection code.")
        // The device's time zone, so "tomorrow at 9am" means 9am where the person is.
        val body = JSONObject().put("text", clean).put("defaultList", defaultList.ifBlank { "Inbox" }).put("tz", java.util.TimeZone.getDefault().id)
        if (!id.isNullOrBlank()) body.put("id", id)
        return try {
            val conn = URL(cfg.server.trimEnd('/') + "/api/capture/say").openConnection() as HttpURLConnection
            conn.requestMethod = "POST"
            conn.connectTimeout = 10_000
            conn.readTimeout = 15_000
            conn.doOutput = true
            conn.setRequestProperty("Authorization", "Bearer " + cfg.token.trim())
            conn.setRequestProperty("Content-Type", "application/json")
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            val code = conn.responseCode
            val response = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() } ?: ""
            val json = try { JSONObject(response) } catch (e: Exception) { JSONObject() }
            when {
                code in 200..299 -> AddResult(Outcome.ADDED, json.optString("message").ifBlank { "Added." }, json.optString("listName"), "", json.optBoolean("review"))
                code == 401 -> AddResult(Outcome.AUTH, "The connection code no longer works. Make a new one in ToDone.")
                code >= 500 || code == 408 || code == 429 -> AddResult(Outcome.RETRY, "ToDone is not answering right now ($code).")
                else -> AddResult(Outcome.REJECTED, json.optString("error").ifBlank { "ToDone said $code." })
            }
        } catch (e: IOException) {
            AddResult(Outcome.RETRY, "Can't reach ${cfg.server}. Are you connected?")
        }
    }

    /** Takes back what a sentence added (it was heard wrong). `id` is the sentence's id. Blocking. */
    fun undo(cfg: Config, id: String): AddResult {
        val base = normalizeServer(cfg.server) ?: return AddResult(Outcome.REJECTED, "That address does not look right.")
        return try {
            val conn = URL("$base/api/capture/say/$id/undo").openConnection() as HttpURLConnection
            conn.requestMethod = "POST"
            conn.connectTimeout = 10_000
            conn.readTimeout = 15_000
            conn.setRequestProperty("Authorization", "Bearer " + cfg.token.trim())
            val code = conn.responseCode
            val response = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() } ?: ""
            val removed = try { JSONObject(response).optInt("removed") } catch (e: Exception) { 0 }
            when {
                code in 200..299 -> AddResult(Outcome.ADDED, "Taken back: $removed ${if (removed == 1) "task" else "tasks"} removed.")
                code == 404 -> AddResult(Outcome.REJECTED, "There is nothing left to take back.")
                code == 401 -> AddResult(Outcome.AUTH, "The connection code no longer works.")
                else -> AddResult(Outcome.RETRY, "Couldn't undo that right now ($code).")
            }
        } catch (e: IOException) {
            AddResult(Outcome.RETRY, "Can't reach the server to undo that.")
        }
    }

    /** Asks the server whether the address and connection code work (lists what the code may add to). Blocking. */
    fun check(cfg: Config): AddResult {
        val base = normalizeServer(cfg.server) ?: return AddResult(Outcome.REJECTED, "That address does not look right. Use something like https://todone.example.org")
        if (cfg.token.isBlank()) return AddResult(Outcome.AUTH, "Enter the connection code.")
        return try {
            val conn = URL("$base/api/capture/targets").openConnection() as HttpURLConnection
            conn.connectTimeout = 10_000
            conn.readTimeout = 15_000
            conn.setRequestProperty("Authorization", "Bearer " + cfg.token.trim())
            val code = conn.responseCode
            when {
                code in 200..299 -> AddResult(Outcome.ADDED, "Connected. The connection code works.")
                code == 401 -> AddResult(Outcome.AUTH, "The server answered, but the connection code was not accepted. Make a new one in ToDone.")
                else -> AddResult(Outcome.RETRY, "The server answered $code. Check the address.")
            }
        } catch (e: IOException) {
            AddResult(Outcome.RETRY, "Can't reach $base. Are you connected?")
        }
    }
}
