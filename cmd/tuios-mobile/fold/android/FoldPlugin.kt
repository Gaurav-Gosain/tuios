package dev.mygo

import android.app.Activity
import androidx.core.util.Consumer
import androidx.window.java.layout.WindowInfoTrackerCallbackAdapter
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker
import androidx.window.layout.WindowLayoutInfo
import org.json.JSONObject

/** FF2: a foldable's posture and its hinge in the window, from Jetpack WindowManager. */
class FoldPlugin : MyGoPlugin {
    private var tracker: WindowInfoTrackerCallbackAdapter? = null
    private var activity: Activity? = null
    private val listener = Consumer<WindowLayoutInfo> { info -> PluginHost.emit("tuiosfold", "state", state(info)) }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "start" -> {
                val a = PluginHost.activity
                if (a == null) {
                    reply.failure(PluginFailure("NoActivity", "no activity"))
                    return
                }
                if (activity !== a) {
                    val t = tracker ?: WindowInfoTrackerCallbackAdapter(WindowInfoTracker.getOrCreate(a))
                    tracker = t
                    t.removeWindowLayoutInfoListener(listener)
                    t.addWindowLayoutInfoListener(a, a.mainExecutor, listener)
                    activity = a
                }
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun state(info: WindowLayoutInfo): JSONObject {
        val out = JSONObject().put("posture", "flat")
        val f = info.displayFeatures.filterIsInstance<FoldingFeature>().firstOrNull() ?: return out
        val a = activity ?: return out
        val density = a.resources.displayMetrics.density
        // The bounds are in the window; MyGo's content fills the window.
        val b = f.bounds
        out.put("x", b.left / density)
        out.put("y", b.top / density)
        out.put("w", b.width() / density)
        out.put("h", b.height() / density)
        out.put("separating", f.isSeparating)
        if (f.state == FoldingFeature.State.HALF_OPENED) {
            out.put("posture", if (f.orientation == FoldingFeature.Orientation.VERTICAL) "book" else "tabletop")
        }
        return out
    }
}
