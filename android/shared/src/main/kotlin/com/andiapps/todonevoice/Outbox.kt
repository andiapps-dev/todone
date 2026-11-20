package com.andiapps.todonevoice

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** One sentence waiting to be sent. The id is made up here, and makes a resend safe (see TodoneClient). */
data class PendingItem(val id: String, val text: String, val list: String, val at: Long = 0L)

/** Where the waiting items are kept. */
interface Store {
    fun read(): String
    fun write(value: String)
}

/** On the device, in the app's private storage, so items survive the app being closed or the phone restarting. */
class PrefsStore(ctx: Context, file: String = "todone_outbox") : Store {
    private val prefs = ctx.applicationContext.getSharedPreferences(file, Context.MODE_PRIVATE)
    override fun read(): String = prefs.getString("items", "[]") ?: "[]"
    override fun write(value: String) { prefs.edit().putString("items", value).apply() }
}

class MemoryStore : Store {
    private var value = "[]"
    override fun read() = value
    override fun write(value: String) { this.value = value }
}

/** Sentences that could not be sent yet, oldest first. */
class Outbox(private val store: Store) {
    @Synchronized fun all(): List<PendingItem> {
        val arr = try { JSONArray(store.read()) } catch (e: Exception) { JSONArray() }
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            // "title" is what an earlier version called it.
            PendingItem(o.getString("id"), o.optString("text").ifBlank { o.optString("title") }, o.optString("list", "Inbox"), o.optLong("at", 0L))
        }
    }

    @Synchronized fun add(items: List<PendingItem>) = save(all() + items)

    @Synchronized fun remove(id: String) = save(all().filterNot { it.id == id })

    val size: Int @Synchronized get() = all().size

    private fun save(items: List<PendingItem>) {
        val arr = JSONArray()
        for (i in items) arr.put(JSONObject().put("id", i.id).put("text", i.text).put("list", i.list).put("at", i.at))
        store.write(arr.toString())
    }
}
