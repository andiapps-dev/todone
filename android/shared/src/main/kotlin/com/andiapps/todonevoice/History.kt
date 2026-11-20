package com.andiapps.todonevoice

import org.json.JSONArray
import org.json.JSONObject

/** One thing that happened to a sentence: when, what was said, what ToDone (or this app) answered. */
data class HistoryEntry(val at: Long, val kind: VoiceAdder.Kind, val text: String, val message: String)

/** The last few things added, kept on the device so the app can show recent activity. Never sent anywhere. */
class History(private val store: Store, private val now: () -> Long = System::currentTimeMillis) {
    @Synchronized fun all(): List<HistoryEntry> {
        val arr = try { JSONArray(store.read()) } catch (e: Exception) { JSONArray() }
        return (0 until arr.length()).mapNotNull { i ->
            val o = arr.optJSONObject(i) ?: return@mapNotNull null
            val kind = VoiceAdder.Kind.entries.firstOrNull { it.name == o.optString("kind") } ?: return@mapNotNull null
            HistoryEntry(o.optLong("at"), kind, o.optString("text"), o.optString("message"))
        }
    }

    /** Newest first; only the most recent [MAX] are kept. */
    @Synchronized fun add(kind: VoiceAdder.Kind, text: String, message: String) {
        val keep = (listOf(HistoryEntry(now(), kind, text, message)) + all()).take(MAX)
        val arr = JSONArray()
        for (e in keep) arr.put(JSONObject().put("at", e.at).put("kind", e.kind.name).put("text", e.text).put("message", e.message))
        store.write(arr.toString())
    }

    @Synchronized fun clear() = store.write("[]")

    companion object { const val MAX = 30 }
}
