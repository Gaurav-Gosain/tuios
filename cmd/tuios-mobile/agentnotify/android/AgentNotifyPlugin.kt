package dev.mygo

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.RemoteInput
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import org.json.JSONObject

private const val CHANNEL = "tuios.agents"
private const val PLUGIN = "tuiosnotify"
private const val REPLY_KEY = "tuios.reply"

/** Rich notifications for agents that wait: Approve, Deny, and a reply typed in place. */
class AgentNotifyPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context
        when (method) {
            "allow" -> {
                if (Build.VERSION.SDK_INT < 33 || ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
                    reply.success(JSONObject().put("granted", true))
                    return
                }
                PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) { granted ->
                    reply.success(JSONObject().put("granted", granted))
                }
            }
            "post" -> {
                AgentNotices.post(ctx, args)
                reply.success(null)
            }
            "settle" -> {
                AgentNotices.settle(ctx, args.optString("id"), args.optString("title"), args.optString("body"))
                reply.success(null)
            }
            "cancel" -> {
                AgentNotices.manager(ctx).cancel(args.optString("id"), 0)
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}

object AgentNotices {
    fun manager(ctx: Context): NotificationManager {
        val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (nm.getNotificationChannel(CHANNEL) == null) {
            val ch = NotificationChannel(CHANNEL, "Agents that wait for you", NotificationManager.IMPORTANCE_HIGH)
            ch.description = "An agent asks for an answer or for approval."
            nm.createNotificationChannel(ch)
        }
        return nm
    }

    private fun open(ctx: Context): PendingIntent? {
        val i = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName) ?: return null
        i.addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(ctx, 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun action(ctx: Context, a: JSONObject, what: String, mutable: Boolean): PendingIntent {
        val i = Intent(ctx, AgentNotifyReceiver::class.java)
            .setAction("dev.tuios.mobile.$what")
            .putExtra("id", a.optString("id"))
            .putExtra("title", a.optString("title"))
            .putExtra("session", a.optString("session"))
            .putExtra("window", a.optString("window"))
            .putExtra("prompt_id", a.optString("prompt_id"))
            .putExtra("action", what)
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (mutable) PendingIntent.FLAG_MUTABLE else PendingIntent.FLAG_IMMUTABLE
        return PendingIntent.getBroadcast(ctx, (a.optString("id") + what).hashCode(), i, flags)
    }

    /** Approve and Reply act for the person: Android asks to unlock the device first (Android 12 and later). Deny does not. */
    private fun locked(b: Notification.Action.Builder): Notification.Action.Builder {
        if (Build.VERSION.SDK_INT >= 31) b.setAuthenticationRequired(true)
        return b
    }

    fun post(ctx: Context, a: JSONObject) {
        val body = a.optString("body")
        val b = Notification.Builder(ctx, CHANNEL)
            .setSmallIcon(ctx.applicationInfo.icon)
            .setContentTitle(a.optString("title"))
            .setContentText(body)
            .setStyle(Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setOnlyAlertOnce(true)
        open(ctx)?.let { b.setContentIntent(it) }
        if (a.optBoolean("approve")) {
            b.addAction(locked(Notification.Action.Builder(null as Icon?, "Approve", action(ctx, a, "approve", false))).build())
        }
        if (a.optBoolean("deny")) {
            b.addAction(Notification.Action.Builder(null as Icon?, "Deny", action(ctx, a, "deny", false)).build())
        }
        if (a.optBoolean("reply")) {
            val input = RemoteInput.Builder(REPLY_KEY).setLabel("Reply to the agent").build()
            b.addAction(
                locked(Notification.Action.Builder(null as Icon?, "Reply", action(ctx, a, "reply", true)))
                    .addRemoteInput(input)
                    .setAllowGeneratedReplies(false)
                    .build()
            )
        }
        manager(ctx).notify(a.optString("id"), 0, b.build())
    }

    /** Replaces a notification with a plain one, which Android also needs after a reply, to stop its spinner. */
    fun settle(ctx: Context, id: String, title: String, body: String) {
        val b = Notification.Builder(ctx, CHANNEL)
            .setSmallIcon(ctx.applicationInfo.icon)
            .setContentTitle(title)
            .setContentText(body)
            .setOnlyAlertOnce(true)
            .setTimeoutAfter(8000)
        open(ctx)?.let { b.setContentIntent(it) }
        manager(ctx).notify(id, 0, b.build())
    }
}

/** Hears the buttons and the replies of the notifications, and hands them to Go. */
class AgentNotifyReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, i: Intent) {
        val id = i.getStringExtra("id") ?: return
        val what = i.getStringExtra("action") ?: return
        val o = JSONObject()
            .put("id", id)
            .put("session", i.getStringExtra("session") ?: "")
            .put("window", i.getStringExtra("window") ?: "")
            .put("prompt_id", i.getStringExtra("prompt_id") ?: "")
            .put("action", what)
        RemoteInput.getResultsFromIntent(i)?.getCharSequence(REPLY_KEY)?.let { o.put("text", it.toString()) }
        AgentNotices.settle(ctx, id, i.getStringExtra("title") ?: "", "Sending")
        try {
            PluginHost.emit(PLUGIN, "action", o)
        } catch (e: Throwable) {
            // The app's Go code is not running: the answer cannot go on.
            AgentNotices.settle(ctx, id, i.getStringExtra("title") ?: "", "Open tuios to answer")
        }
    }
}
