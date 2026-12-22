package dev.mygo

import android.app.Activity
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.os.Build
import android.speech.RecognizerIntent
import org.json.JSONObject
import java.io.File

class PromptMediaPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "dictate" -> dictate(reply)
            "decode" -> Thread {
                try {
                    if (Build.VERSION.SDK_INT >= 28) {
                        val source = ImageDecoder.createSource(File(args.getString("path")))
                        val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                            val w = info.size.width
                            val h = info.size.height
                            val scale = args.getInt("side").toDouble() / maxOf(w, h)
                            if (scale < 1) {
                                decoder.setTargetSize(maxOf(1, (w * scale).toInt()), maxOf(1, (h * scale).toInt()))
                            }
                        }
                        try {
                            File(args.getString("output")).outputStream().use {
                                check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                            }
                        } finally {
                            bitmap.recycle()
                        }
                    }
                    reply.success(Build.VERSION.SDK_INT >= 28)
                } catch (e: Exception) {
                    reply.failure(PluginFailure("DecodeFailed"))
                }
            }.start()
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun dictate(reply: PluginReply) {
        val intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1)
        }
        try {
            PluginHost.startForResult(intent) { code, data ->
                val words = if (code == Activity.RESULT_OK) {
                    data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
                } else null
                reply.success(JSONObject().put("text", words.orEmpty()))
            }
        } catch (e: Exception) {
            reply.failure(PluginFailure("SpeechUnavailable"))
        }
    }
}
