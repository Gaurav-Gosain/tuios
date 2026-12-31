package dev.mygo

import android.app.Activity
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.speech.RecognizerIntent
import android.webkit.MimeTypeMap
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

class PromptMediaPlugin : MyGoPlugin {
    private val microphone = MicrophoneWatch()
    private val reader = AnswerReader()

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "micRetry" -> reply.success(PluginHost.activity?.shouldShowRequestPermissionRationale(android.Manifest.permission.RECORD_AUDIO) == true)
            "watchMic" -> reply.success(microphone.start())
            "unwatchMic" -> {
                microphone.stop()
                reply.success(null)
            }
            "read" -> reader.read(args.getString("text"), reply)
            "stopReading" -> {
                reader.stop()
                reply.success(null)
            }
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
            "clip" -> reply.success(JSONObject().put("kind", clipKind()))
            "paste" -> paste(reply)
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private val clipboard
        get() = PluginHost.context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager

    private val words = setOf(
        ClipDescription.MIMETYPE_TEXT_PLAIN,
        ClipDescription.MIMETYPE_TEXT_HTML,
        ClipDescription.MIMETYPE_TEXT_URILIST,
        ClipDescription.MIMETYPE_TEXT_INTENT,
    )

    // The description alone shows no note of the system that the app read the
    // clipboard.
    private fun clipKind(): String {
        val about = clipboard.primaryClipDescription ?: return ""
        val types = (0 until about.mimeTypeCount).map { about.getMimeType(it) }
        return when {
            types.any { it.startsWith("image/") } -> "picture"
            types.any { it !in words } -> "file"
            else -> ""
        }
    }

    private fun paste(reply: PluginReply) {
        val clip = clipboard.primaryClip
        val all = (0 until (clip?.itemCount ?: 0)).mapNotNull { clip?.getItemAt(it)?.uri }.filter { it.scheme == "content" }
        val picture = clip?.description?.hasMimeType("image/*") ?: false
        Thread {
            try {
                val images = if (picture) all.filter { PluginHost.context.contentResolver.getType(it)?.startsWith("image/") ?: false } else all
                val uris = images.ifEmpty { all }
                val base = File(PluginHost.context.cacheDir, "paste/${System.nanoTime()}")
                val paths = JSONArray()
                uris.forEachIndexed { i, uri ->
                    val dir = File(base, i.toString()).apply { mkdirs() }
                    val to = File(dir, nameOf(uri))
                    PluginHost.context.contentResolver.openInputStream(uri)?.use { from -> to.outputStream().use { from.copyTo(it) } }
                    if (to.exists()) paths.put(to.absolutePath)
                }
                reply.success(JSONObject().put("paths", paths))
            } catch (e: Exception) {
                reply.failure(PluginFailure("PasteFailed"))
            }
        }.start()
    }

    private fun nameOf(uri: Uri): String {
        val files = PluginHost.context.contentResolver
        val name = files.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
        val plain = File(name.orEmpty()).name
        if (plain.isNotEmpty() && plain != "." && plain != "..") return plain
        val ext = files.getType(uri)?.let { MimeTypeMap.getSingleton().getExtensionFromMimeType(it) }
        return if (ext == null) "file" else "file.$ext"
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
