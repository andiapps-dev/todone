package com.andiapps.todonevoice

import com.sun.net.httpserver.HttpServer
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress

/** The client against a stand-in server that speaks ToDone's /api/capture/say (see docs/API.md). */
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

    @Test fun sendsTheSentenceWithTheCodeAndShowsTheServersAnswer() {
        val url = serve(201, """{"message":"Added 3 items to Groceries › Shoprite.","listName":"Groceries","tasks":[]}""")
        val r = TodoneClient.say(Config(url + "/", "tdn_secret", "Inbox"), "  add milk,  eggs and bread to shoprite groceries ", "Inbox", id = "abc-1")
        assertTrue(r.message, r.ok)
        assertEquals("Added 3 items to Groceries › Shoprite.", r.message) // the server decides and words it
        assertEquals("/api/capture/say POST", seenPath)
        assertEquals("Bearer tdn_secret", seenAuth)
        assertEquals("add milk, eggs and bread to shoprite groceries", seenBody.getString("text")) // whitespace tidied, nothing else
        assertEquals("Inbox", seenBody.getString("defaultList"))
        assertEquals("abc-1", seenBody.getString("id"))
        assertEquals(java.util.TimeZone.getDefault().id, seenBody.getString("tz")) // dates are read in the device's zone
    }

    @Test fun aBlankDefaultListMeansInboxAndNoIdIsLeftOut() {
        val url = serve(201, """{"message":"Added “x” to Inbox."}""")
        TodoneClient.say(Config(url, "tdn_x", ""), "x", "")
        assertEquals("Inbox", seenBody.getString("defaultList"))
        assertFalse(seenBody.has("id"))
    }

    @Test fun anAnswerThatNeedsReviewIsStillAnAddedAnswer() {
        // The server never guesses: it files doubtful things for review and says so. That is a success here.
        val url = serve(201, """{"message":"I couldn't match “the garage list” to one of your lists or tasks, so I put 2 items in “Needs review” and will remind you in 5 minutes to review it.","review":true}""")
        val r = TodoneClient.say(Config(url, "tdn_x", "Inbox"), "add paint and tape to the garage list", "Inbox")
        assertEquals(Outcome.ADDED, r.outcome)
        assertTrue("and it is marked as needing a look", r.review)
        assertTrue(r.message, r.message.contains("remind you in 5 minutes"))
    }

    @Test fun anExpiredCodeKeepsTheSentence() {
        val url = serve(401, """{"error":"not signed in"}""")
        val r = TodoneClient.say(Config(url, "tdn_old", "Inbox"), "x", "Inbox")
        assertEquals(Outcome.AUTH, r.outcome)
        assertTrue(r.message, r.message.contains("connection code"))
    }

    @Test fun aServerThatIsDownIsRetriedNotDropped() {
        for (code in listOf(500, 502, 503, 429, 408)) {
            val url = serve(code, "{}")
            assertEquals("status $code", Outcome.RETRY, TodoneClient.say(Config(url, "tdn_x", "Inbox"), "x", "Inbox").outcome)
            server?.stop(0)
        }
    }

    @Test fun aRefusalIsFinalAndPassesOnTheServersWords() {
        val url = serve(400, """{"error":"bad request: there was nothing to add"}""")
        val r = TodoneClient.say(Config(url, "tdn_x", "Inbox"), "add", "Inbox")
        assertEquals(Outcome.REJECTED, r.outcome)
        assertTrue(r.message, r.message.contains("nothing to add"))
    }

    @Test fun saysSoWhenTheServerCannotBeReached() {
        val r = TodoneClient.say(Config("http://127.0.0.1:1", "tdn_x", "Inbox"), "x", "Inbox")
        assertEquals(Outcome.RETRY, r.outcome)
        assertTrue(r.message, r.message.startsWith("Can't reach"))
    }

    @Test fun refusesNothingAndUnsetupWithoutCallingAnyone() {
        assertEquals(Outcome.REJECTED, TodoneClient.say(Config("http://x", "tdn", "Inbox"), "   ", "Inbox").outcome)
        assertEquals(Outcome.AUTH, TodoneClient.say(Config("", "", "Inbox"), "something", "Inbox").outcome)
        assertEquals(Outcome.AUTH, TodoneClient.say(Config("http://x", "", "Inbox"), "something", "Inbox").outcome)
    }

    @Test fun undoAsksTheServerToTakeTheSentenceBack() {
        val url = serve(200, """{"removed":3}""")
        val r = TodoneClient.undo(Config(url, "tdn_secret", "Inbox"), "abc-1")
        assertTrue(r.message, r.ok)
        assertEquals("Taken back: 3 tasks removed.", r.message)
        assertEquals("/api/capture/say/abc-1/undo POST", seenPath)
        assertEquals("Bearer tdn_secret", seenAuth)
    }

    @Test fun undoWithNothingLeftIsRefusedNotRetried() {
        val url = serve(404, """{"error":"not found"}""")
        assertEquals(Outcome.REJECTED, TodoneClient.undo(Config(url, "tdn_x", "Inbox"), "abc-1").outcome)
    }
}
