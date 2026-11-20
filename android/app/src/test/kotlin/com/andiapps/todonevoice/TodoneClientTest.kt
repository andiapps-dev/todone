package com.andiapps.todonevoice

import com.sun.net.httpserver.HttpServer
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress

/** The client against a stand-in server that speaks ToDone's capture API (see docs/API.md). */
class TodoneClientTest {
    private var server: HttpServer? = null
    private var seenPath = ""
    private var seenAuth = ""
    private var seenBody = JSONObject()

    private fun serve(status: Int, body: String): String {
        val s = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        s.createContext("/") { ex ->
            seenPath = ex.requestURI.path + " " + ex.requestMethod
            seenAuth = ex.requestHeaders.getFirst("Authorization") ?: ""
            seenBody = JSONObject(ex.requestBody.readBytes().toString(Charsets.UTF_8).ifBlank { "{}" })
            val bytes = body.toByteArray()
            ex.sendResponseHeaders(status, bytes.size.toLong())
            ex.responseBody.use { it.write(bytes) }
        }
        s.start()
        server = s
        return "http://127.0.0.1:${s.address.port}"
    }

    @After fun stop() { server?.stop(0) }

    @Test fun sendsTheWordsToTheCaptureApiWithTheCode() {
        val url = serve(201, """{"listId":"l1","listName":"Groceries","taskId":"t1","duplicate":false}""")
        val r = TodoneClient.addTask(Config(url + "/", "tdn_secret", "Groceries"), "  Buy   milk ", due = "2026-12-01", notes = "the oat one")
        assertTrue(r.message, r.ok)
        assertEquals("Added “Buy milk” to Groceries.", r.message)
        assertEquals("t1", r.taskId)
        assertEquals("/api/capture POST", seenPath)
        assertEquals("Bearer tdn_secret", seenAuth)
        assertEquals("Buy milk", seenBody.getString("title")) // whitespace tidied
        assertEquals("Groceries", seenBody.getString("newList"))
        assertEquals("2026-12-01", seenBody.getString("due"))
        assertEquals("the oat one", seenBody.getString("summary"))
        assertFalse("a plain task has no link", seenBody.has("url"))
    }

    @Test fun leavesOutWhatWasNotGiven() {
        val url = serve(201, """{"listName":"Inbox","taskId":"t"}""")
        TodoneClient.addTask(Config(url, "tdn_x", ""), "Call mom")
        assertFalse(seenBody.has("due"))
        assertFalse(seenBody.has("summary"))
        assertEquals("a blank default list means Inbox", "Inbox", seenBody.getString("newList"))
    }

    @Test fun saysSoWhenTheCodeNoLongerWorks() {
        val url = serve(401, """{"error":"not signed in"}""")
        val r = TodoneClient.addTask(Config(url, "tdn_old", "Inbox"), "x")
        assertFalse(r.ok)
        assertTrue(r.message, r.message.contains("connection code"))
    }

    @Test fun passesOnTheServersOwnExplanation() {
        val url = serve(400, """{"error":"bad request: due must be a date like 2026-12-01"}""")
        val r = TodoneClient.addTask(Config(url, "tdn_x", "Inbox"), "x", due = "soon")
        assertFalse(r.ok)
        assertTrue(r.message, r.message.contains("due must be a date"))
    }

    @Test fun saysSoWhenTheServerCannotBeReached() {
        val r = TodoneClient.addTask(Config("http://127.0.0.1:1", "tdn_x", "Inbox"), "x")
        assertFalse(r.ok)
        assertTrue(r.message, r.message.startsWith("Can't reach"))
    }

    @Test fun refusesNothingAndUnsetupWithoutCallingAnyone() {
        assertFalse(TodoneClient.addTask(Config("http://x", "tdn", "Inbox"), "   ").ok)
        assertFalse(TodoneClient.addTask(Config("", "", "Inbox"), "something").ok)
        assertFalse(TodoneClient.addTask(Config("http://x", "", "Inbox"), "something").ok)
    }
}
