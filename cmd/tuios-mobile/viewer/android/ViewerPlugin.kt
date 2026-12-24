package dev.mygo

import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.ImageDecoder
import android.graphics.pdf.PdfRenderer
import android.os.Build
import android.os.ParcelFileDescriptor
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import kotlin.math.max

class ViewerPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "open" -> open(File(args.getString("path")), reply)
            "picture" -> work(reply) { picture(File(args.getString("path")), File(args.getString("out")), args.getInt("max_px")) }
            "pdf" -> work(reply) { pdf(File(args.getString("path")), File(args.getString("out")), args.getInt("page"), args.getInt("max_px")) }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun work(reply: PluginReply, run: () -> JSONObject) {
        Thread {
            try {
                reply.success(run())
            } catch (e: Throwable) {
                reply.failure(PluginFailure("Failed", e.message ?: e.toString()))
            }
        }.start()
    }

    private fun open(f: File, reply: PluginReply) {
        val ctx = PluginHost.context
        try {
            val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".mygo.files", f)
            val mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(f.extension.lowercase()) ?: "application/octet-stream"
            val view = Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            ctx.startActivity(Intent.createChooser(view, null).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION))
            reply.success(null)
        } catch (e: ActivityNotFoundException) {
            reply.failure(PluginFailure("NoApp", "Install an app for this kind of file."))
        } catch (e: IllegalArgumentException) {
            reply.failure(PluginFailure("Failed", e.message ?: e.toString()))
        }
    }

    private fun picture(f: File, out: File, most: Int): JSONObject {
        val b = if (Build.VERSION.SDK_INT >= 28) {
            ImageDecoder.decodeBitmap(ImageDecoder.createSource(f)) { d, info, _ ->
                d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                val long = max(info.size.width, info.size.height)
                if (long > most) d.setTargetSize(max(1, info.size.width * most / long), max(1, info.size.height * most / long))
            }
        } else {
            val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(f.path, o)
            o.inSampleSize = 1
            while (max(o.outWidth, o.outHeight) / o.inSampleSize > most) o.inSampleSize *= 2
            o.inJustDecodeBounds = false
            BitmapFactory.decodeFile(f.path, o) ?: throw IllegalArgumentException("not a picture")
        }
        return keep(b, out)
    }

    private fun pdf(f: File, out: File, page: Int, most: Int): JSONObject = synchronized(ViewerPlugin::class.java) {
        ParcelFileDescriptor.open(f, ParcelFileDescriptor.MODE_READ_ONLY).use { fd ->
            PdfRenderer(fd).use { doc ->
                doc.openPage((page - 1).coerceIn(0, doc.pageCount - 1)).use { p ->
                    val by = most.toFloat() / max(p.width, p.height)
                    val b = Bitmap.createBitmap(max(1, (p.width * by).toInt()), max(1, (p.height * by).toInt()), Bitmap.Config.ARGB_8888)
                    b.eraseColor(Color.WHITE)
                    p.render(b, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                    keep(b, out).put("pages", doc.pageCount)
                }
            }
        }
    }

    private fun keep(b: Bitmap, out: File): JSONObject {
        FileOutputStream(out).use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
        b.recycle()
        return JSONObject()
    }
}
