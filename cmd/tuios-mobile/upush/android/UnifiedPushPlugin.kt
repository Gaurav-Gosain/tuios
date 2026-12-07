package dev.mygo

import android.app.BroadcastOptions
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject

/**
 * N3: UnifiedPush for tuios. It finds the distributors on the phone,
 * registers with one, and hands each endpoint and push to Go. Go holds the
 * keys and decrypts the push (RFC 8291), so this code never sees the text.
 *
 * A push that comes while Go does not run starts Go without a window
 * (HostImpl.startHeadless) and waits in a queue until Go listens ("ready").
 */
class UnifiedPushPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context
        when (method) {
            "distributors" -> reply.success(JSONObject().put("list", UnifiedPush.distributors(ctx)))
            "register" -> {
                UnifiedPush.send(ctx, UnifiedPush.REGISTER, args.optString("distributor"), args.optString("token"), args.optString("vapid"))
                reply.success(null)
            }
            "unregister" -> {
                UnifiedPush.send(ctx, UnifiedPush.UNREGISTER, args.optString("distributor"), args.optString("token"), "")
                reply.success(null)
            }
            "ready" -> {
                UnifiedPush.ready()
                reply.success(null)
            }
            "handled" -> {
                UnifiedPush.handled(args.optLong("seq"))
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}

object UnifiedPush {
    const val ID = "tuiosupush"
    const val REGISTER = "org.unifiedpush.android.distributor.REGISTER"
    const val UNREGISTER = "org.unifiedpush.android.distributor.UNREGISTER"
    private const val ACK = "org.unifiedpush.android.distributor.MESSAGE_ACK"
    private const val PREFS = "tuios.upush"

    private val queue = ArrayList<Pair<String, JSONObject>>()
    private var listening = false
    private val pending = HashMap<Long, BroadcastReceiver.PendingResult>()
    private var seq = 0L

    /**
     * Keeps a MESSAGE broadcast open until Go says it has shown the push, at
     * most 9 seconds. Android sends the next broadcast to this receiver only
     * after this one ends, so a fixed wait would hold back the pushes after it.
     */
    fun hold(r: BroadcastReceiver.PendingResult): Long {
        val n: Long
        synchronized(pending) {
            n = ++seq
            pending[n] = r
        }
        Handler(Looper.getMainLooper()).postDelayed({ handled(n) }, 9000)
        return n
    }

    fun handled(n: Long) {
        val r = synchronized(pending) { pending.remove(n) } ?: return
        r.finish()
    }

    fun distributors(ctx: Context): JSONArray {
        val pm = ctx.packageManager
        val out = JSONArray()
        val seen = HashSet<String>()
        for (r in pm.queryBroadcastReceivers(Intent(REGISTER), 0)) {
            val pkg = r.activityInfo?.packageName ?: continue
            if (pkg == ctx.packageName || !seen.add(pkg)) continue
            out.put(JSONObject().put("package", pkg).put("name", r.activityInfo.applicationInfo.loadLabel(pm).toString()))
        }
        return out
    }

    fun send(ctx: Context, action: String, distributor: String, token: String, vapid: String) {
        val i = Intent(action).setPackage(distributor).putExtra("token", token)
        if (action == REGISTER) {
            i.putExtra("message", "tuios")
            if (vapid.isNotEmpty()) i.putExtra("vapid", vapid)
            ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString("d:$token", distributor).apply()
        }
        // Distributors of the older spec read the app's package name; newer
        // ones read the PendingIntent below SDK 34, and the shared identity
        // from SDK 34.
        i.putExtra("application", ctx.packageName)
        i.putExtra("pi", PendingIntent.getBroadcast(ctx, 0, Intent("dev.tuios.upush.ID").setPackage(ctx.packageName), PendingIntent.FLAG_IMMUTABLE))
        if (Build.VERSION.SDK_INT >= 34) {
            ctx.sendBroadcast(i, null, BroadcastOptions.makeBasic().setShareIdentityEnabled(true).toBundle())
        } else {
            ctx.sendBroadcast(i)
        }
    }

    fun ack(ctx: Context, token: String, id: String) {
        val d = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString("d:$token", null) ?: return
        ctx.sendBroadcast(Intent(ACK).setPackage(d).putExtra("token", token).putExtra("id", id))
    }

    /** Hands an event to Go, or keeps it and starts Go when Go does not listen yet. Main thread. */
    fun emit(ctx: Context, event: String, data: JSONObject) {
        synchronized(queue) {
            if (!listening) {
                queue.add(event to data)
                HostImpl.startHeadless(ctx.applicationContext)
                return
            }
        }
        PluginHost.emit(ID, event, data)
    }

    fun ready() {
        val kept: List<Pair<String, JSONObject>>
        synchronized(queue) {
            listening = true
            kept = ArrayList(queue)
            queue.clear()
        }
        for ((e, d) in kept) PluginHost.emit(ID, e, d)
    }
}

/** What the distributor sends: the connector's four actions of the UnifiedPush spec. */
class UnifiedPushReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, i: Intent) {
        val token = i.getStringExtra("token") ?: return
        val o = JSONObject().put("token", token)
        when (i.action) {
            "org.unifiedpush.android.connector.NEW_ENDPOINT" -> {
                o.put("endpoint", i.getStringExtra("endpoint") ?: return)
                UnifiedPush.emit(ctx, "endpoint", o)
            }
            "org.unifiedpush.android.connector.MESSAGE" -> {
                val body = i.getByteArrayExtra("bytesMessage") ?: return
                o.put("body", Base64.encodeToString(body, Base64.NO_WRAP))
                i.getStringExtra("id")?.let { UnifiedPush.ack(ctx, token, it) }
                // Android ends a receiver's process soon after onReceive: keep
                // it while Go starts, decrypts and posts.
                o.put("seq", UnifiedPush.hold(goAsync()))
                UnifiedPush.emit(ctx, "message", o)
            }
            "org.unifiedpush.android.connector.REGISTRATION_FAILED" -> {
                o.put("reason", i.getStringExtra("reason") ?: "")
                UnifiedPush.emit(ctx, "failed", o)
            }
            "org.unifiedpush.android.connector.UNREGISTERED" -> UnifiedPush.emit(ctx, "unregistered", o)
        }
    }
}
