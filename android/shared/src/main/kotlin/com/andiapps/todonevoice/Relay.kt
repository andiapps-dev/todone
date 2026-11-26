package com.andiapps.todonevoice

/**
 * How the watch and the phone talk. The watch has no network of its own (no Wi-Fi), so it never contacts ToDone:
 * it hands the sentence to the phone over Bluetooth (the Wear OS Data Layer, which keeps an item until the other
 * side is reachable), and the phone app sends it to the server, retries in the background, and answers.
 *
 *   watch -> phone   /todone/say/<id>   {text}
 *   phone -> watch   /todone/ack/<id>   {ok, message, signal}
 *
 * The id is made on the watch and travels all the way to the server, so a sentence delivered twice (by either hop)
 * is added once. The watch holds no server address and no connection code.
 */
object RelayPaths {
    const val SAY = "/todone/say/"
    const val ACK = "/todone/ack/"
}

/**
 * What the phone tells the watch. `ok` means the phone has the sentence safe (sent, or kept to send later);
 * `signal` says which of those, and whether it needs a look (see [Signal]).
 */
class RelayAck(val ok: Boolean, val message: String, val signal: String)

fun ackFor(r: VoiceResult): RelayAck = RelayAck(ok = r.refused == 0, message = r.message, signal = r.signal.name)
