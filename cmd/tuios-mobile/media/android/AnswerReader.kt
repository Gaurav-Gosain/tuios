package dev.mygo

import android.os.Handler
import android.os.Looper
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener

internal class AnswerReader {
    private val main = Handler(Looper.getMainLooper())
    private var engine: TextToSpeech? = null
    private var pending: PluginReply? = null

    fun stop() {
        val old = pending ?: return
        pending = null
        engine?.stop()
        engine?.shutdown()
        engine = null
        old.success(null)
    }

    fun read(text: String, reply: PluginReply) {
        stop()
        pending = reply
        fun finish(ok: Boolean) {
            main.post {
                if (pending === reply) {
                    pending = null
                    engine?.shutdown()
                    engine = null
                    if (ok) reply.success(null) else reply.failure(PluginFailure("NoVoice"))
                }
            }
        }
        try {
            engine = TextToSpeech(PluginHost.context) { status ->
                main.post {
                    if (pending !== reply) return@post
                    val tts = engine
                    if (status != TextToSpeech.SUCCESS || tts == null) {
                        finish(false)
                        return@post
                    }
                    val language = tts.voice?.locale?.language
                    val voice = tts.voices?.firstOrNull { !it.isNetworkConnectionRequired && it.locale.language == language }
                    if (voice == null || tts.setVoice(voice) != TextToSpeech.SUCCESS) {
                        finish(false)
                        return@post
                    }
                    tts.setOnUtteranceProgressListener(object : UtteranceProgressListener() {
                        override fun onStart(id: String) {}
                        override fun onDone(id: String) { if (id == "end") finish(true) }
                        @Deprecated("Android callback")
                        override fun onError(id: String) { finish(false) }
                    })
                    val parts = text.chunked(TextToSpeech.getMaxSpeechInputLength() - 1)
                    parts.forEachIndexed { i, words ->
                        val id = if (i == parts.lastIndex) "end" else i.toString()
                        if (tts.speak(words, TextToSpeech.QUEUE_ADD, null, id) != TextToSpeech.SUCCESS) {
                            finish(false)
                            return@post
                        }
                    }
                }
            }
        } catch (e: Exception) {
            finish(false)
        }
    }
}
