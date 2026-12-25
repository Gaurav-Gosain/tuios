package dev.mygo

import android.Manifest
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.RemoteInput
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import android.os.Handler
import android.os.Looper
import org.json.JSONObject

/**
 * Shows a request as two notifications. The full one is VISIBILITY_SECRET, so
 * a locked screen never shows it, also when the system tells the app late that
 * the screen locked. The short one is VISIBILITY_PUBLIC and is there only
 * while the lock screen shows. A lock screen without a code is one too, and
 * there the device never counts as locked.
 */
class LockCardPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context
        when (method) {
            "show" -> {
                if (Build.VERSION.SDK_INT >= 33 && ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                    reply.failure(PluginFailure("NotAllowed", "notifications are not allowed"))
                    return
                }
                LockCard.show(ctx, args.getString("id"), args.getJSONObject("full"), args.optJSONObject("locked"))
                reply.success(null)
            }
            "close" -> {
                LockCard.close(ctx, args.getString("id"))
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}

object LockCard {
    const val ID = "tuios.lock.id"
    const val ACTION = "tuios.lock.action"
    const val REPLY = "tuios.lock.reply"
    private const val FULL = 0
    private const val LOCKED = 1
    private const val QUIET = "tuios.quiet"

    private val cards = HashMap<String, JSONObject>()
    private var watching = false

    @Synchronized
    fun show(ctx: Context, id: String, full: JSONObject, card: JSONObject?) {
        watch(ctx)
        val nm = manager(ctx)
        val locked = locked(keyguard(ctx))
        val quiet = full.optBoolean("silent")
        if (card == null) {
            cards.remove(id)
            nm.cancel(id, LOCKED)
        } else {
            cards[id] = card
            if (locked) nm.notify(id, LOCKED, build(ctx, id, card, true, quiet))
        }
        nm.notify(id, FULL, build(ctx, id, full, false, quiet || locked && card != null))
    }

    @Synchronized
    fun close(ctx: Context, id: String) {
        cards.remove(id)
        manager(ctx).cancel(id, FULL)
        manager(ctx).cancel(id, LOCKED)
    }

    @Synchronized
    private fun turn(ctx: Context, locked: Boolean) {
        val nm = manager(ctx)
        if (!locked) {
            for (n in nm.activeNotifications) if (n.id == LOCKED && n.tag != null) nm.cancel(n.tag, LOCKED)
            return
        }
        val shown = nm.activeNotifications.filter { it.id == FULL }.mapNotNull { it.tag }.toSet()
        for ((id, card) in cards) if (id in shown) nm.notify(id, LOCKED, build(ctx, id, card, true, true))
    }

    private fun watch(ctx: Context) {
        if (watching) return
        watching = true
        val app = ctx.applicationContext
        val f = IntentFilter(Intent.ACTION_SCREEN_OFF)
        f.addAction(Intent.ACTION_SCREEN_ON)
        f.addAction(Intent.ACTION_USER_PRESENT)
        app.registerReceiver(object : BroadcastReceiver() {
            override fun onReceive(c: Context, i: Intent) {
                val km = keyguard(c)
                turn(app, locked(km) || i.action == Intent.ACTION_SCREEN_OFF && km.isDeviceSecure)
            }
        }, f)
        if (!locked(keyguard(app))) turn(app, false)
    }

    private fun locked(km: KeyguardManager) = km.isDeviceLocked || km.isKeyguardLocked

    private fun manager(ctx: Context) = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    private fun keyguard(ctx: Context) = ctx.getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager

    private fun build(ctx: Context, id: String, o: JSONObject, locked: Boolean, quiet: Boolean): Notification {
        val level = o.optLong("level")
        val name = ctx.applicationInfo.loadLabel(ctx.packageManager).toString()
        val body = o.optString("body")
        val b = Notification.Builder(ctx, NotificationActions.channel(manager(ctx), name, NotifyCall(level = level, silent = o.optBoolean("silent"))))
            .setSmallIcon(NotificationActions.smallIcon(ctx))
            .setContentTitle(o.optString("title"))
            .setContentText(body)
            .setContentIntent(open(ctx, id))
            .setAutoCancel(true)
            .setVisibility(if (locked) Notification.VISIBILITY_PUBLIC else Notification.VISIBILITY_SECRET)
        o.optString("where").let { if (it.isNotEmpty()) b.setSubText(it) }
        if (level == 2L) b.setCategory(Notification.CATEGORY_REMINDER)
        if (body.contains('\n')) b.setStyle(Notification.BigTextStyle().bigText(body))
        if (quiet) b.setGroup(QUIET).setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
        val buttons = o.optJSONArray("buttons") ?: return b.build()
        for (i in 0 until buttons.length()) button(ctx, id, buttons.getJSONObject(i), locked)?.let { b.addAction(it) }
        return b.build()
    }

    private fun open(ctx: Context, id: String): PendingIntent {
        val i = Intent(ctx, MyGoActivity::class.java).putExtra("mygo.notification", id).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(ctx, id.hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Before Android 12 no button can ask for an unlock, so a locked screen does not get one that needs it. */
    private fun button(ctx: Context, id: String, o: JSONObject, locked: Boolean): Notification.Action? {
        val action = o.getString("id")
        val unlock = o.optBoolean("unlock")
        val opens = o.optBoolean("open")
        if (locked && unlock && !opens && Build.VERSION.SDK_INT < 31) return null
        val hint = o.optString("hint")
        val pi = if (opens) open(ctx, id) else {
            val i = Intent(ctx, LockCardReceiver::class.java).putExtra(ID, id).putExtra(ACTION, action)
            val change = if (hint.isNotEmpty()) PendingIntent.FLAG_MUTABLE else PendingIntent.FLAG_IMMUTABLE
            PendingIntent.getBroadcast(ctx, "$id|$action".hashCode(), i, change or PendingIntent.FLAG_UPDATE_CURRENT)
        }
        val b = Notification.Action.Builder(Icon.createWithResource(ctx, ctx.applicationInfo.icon), o.getString("title"), pi)
        if (hint.isNotEmpty()) b.addRemoteInput(RemoteInput.Builder(REPLY).setLabel(hint).build())
        if (unlock && Build.VERSION.SDK_INT >= 31) b.setAuthenticationRequired(true)
        return b.build()
    }
}

/**
 * Hands a button to Go. When Android ended the app, it starts Go without a
 * window, so that the answer goes at once and not when the app opens again.
 */
class LockCardReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, i: Intent) {
        val id = i.getStringExtra(LockCard.ID) ?: return
        val action = i.getStringExtra(LockCard.ACTION) ?: return
        val text = RemoteInput.getResultsFromIntent(i)?.getCharSequence(LockCard.REPLY)?.toString() ?: ""
        val held = goAsync()
        Handler(Looper.getMainLooper()).postDelayed({ held.finish() }, 9000)
        NotificationActions.deliver(ctx, id, action, text)
        if (!NotificationActions.goStarted) HostImpl.startHeadless(ctx.applicationContext)
    }
}
