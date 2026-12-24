package dev.mygo

import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.graphics.drawable.Icon
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import org.json.JSONObject

/** Starts, changes and ends the card of the agents at work. */
class LiveCardPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context.applicationContext
        try {
            when (method) {
                "start" -> LiveCard.start(ctx, args)
                "update" -> LiveCard.update(ctx, args)
                "end" -> LiveCard.end(ctx, args.optJSONObject("last"))
                else -> {
                    reply.failure(PluginFailure("NoMethod", method))
                    return
                }
            }
            reply.success(null)
        } catch (e: IllegalStateException) {
            LiveCard.forget()
            reply.failure(PluginFailure("NotAllowed", e.toString()))
        } catch (e: SecurityException) {
            LiveCard.forget()
            reply.failure(PluginFailure("NotAllowed", e.toString()))
        }
    }
}

object LiveCard {
    const val ID = "tuios:live"
    const val HIDE = "hide"
    const val NOTE = 0x71f5
    private const val CHANNEL = "tuios.live"

    /** NotificationCompat.EXTRA_REQUEST_PROMOTED_ONGOING: the platform has the setter only from API 36.1. */
    private const val PROMOTE = "android.requestPromotedOngoing"

    private var card: JSONObject? = null
    private var waits = false
    private var service: LiveCardService? = null

    @Synchronized
    fun start(ctx: Context, c: JSONObject) {
        card = c
        manager(ctx).cancel(ID, NOTE)
        ctx.startForegroundService(Intent(ctx, LiveCardService::class.java))
    }

    /** While the screen is off, a change that is not urgent waits until someone can see it. */
    @Synchronized
    fun update(ctx: Context, c: JSONObject) {
        if (card == null) return
        card = c
        if (service == null) return
        waits = !c.optBoolean("urgent") && !power(ctx).isInteractive
        if (!waits) post(ctx, keyguard(ctx).isDeviceLocked)
    }

    @Synchronized
    fun end(ctx: Context, last: JSONObject?) {
        card = null
        waits = false
        service?.let {
            it.stopForeground(Service.STOP_FOREGROUND_REMOVE)
            it.stopSelf()
        }
        val nm = manager(ctx)
        if (last == null) nm.cancel(ID, NOTE) else nm.notify(ID, NOTE, build(ctx, last, false, keyguard(ctx).isDeviceLocked))
    }

    @Synchronized
    fun forget() {
        card = null
    }

    /**
     * Android ends an app that starts a service and does not show its
     * notification, so the service shows it also when the card ended before.
     */
    @Synchronized
    fun ready(s: LiveCardService) {
        service = s
        val c = card
        val n = build(s, c ?: JSONObject().put("title", "tuios"), true, keyguard(s).isDeviceLocked)
        if (Build.VERSION.SDK_INT >= 29) s.startForeground(NOTE, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE) else s.startForeground(NOTE, n)
        if (c != null) return
        s.stopForeground(Service.STOP_FOREGROUND_REMOVE)
        s.stopSelf()
    }

    @Synchronized
    fun gone(s: LiveCardService) {
        if (service === s) service = null
    }

    /** The screen went off or on, or the person unlocked the device. */
    @Synchronized
    fun turned(ctx: Context, off: Boolean) {
        if (card == null || service == null) return
        val km = keyguard(ctx)
        waits = false
        post(ctx, km.isDeviceLocked || off && km.isDeviceSecure)
    }

    private fun post(ctx: Context, locked: Boolean) {
        card?.let { manager(ctx).notify(NOTE, build(ctx, it, true, locked)) }
    }

    private fun build(ctx: Context, c: JSONObject, live: Boolean, locked: Boolean): Notification {
        val nm = manager(ctx)
        if (nm.getNotificationChannel(CHANNEL) == null) {
            val ch = NotificationChannel(CHANNEL, "Agents at work", NotificationManager.IMPORTANCE_LOW)
            ch.setShowBadge(false)
            nm.createNotificationChannel(ch)
        }
        val body = c.optString(if (locked) "short" else "body")
        val b = Notification.Builder(ctx, CHANNEL)
            .setSmallIcon(NotificationActions.smallIcon(ctx))
            .setContentTitle(c.optString("title"))
            .setContentText(body)
            .setStyle(Notification.BigTextStyle().bigText(body))
            .setContentIntent(open(ctx))
            .setOnlyAlertOnce(true)
            .setOngoing(live)
            .setAutoCancel(!live)
            .setCategory(if (live) Notification.CATEGORY_PROGRESS else Notification.CATEGORY_STATUS)
            .setVisibility(if (c.optBoolean("hidden")) Notification.VISIBILITY_SECRET else Notification.VISIBILITY_PUBLIC)
        val since = c.optLong("since")
        b.setShowWhen(since > 0)
        if (since > 0) b.setWhen(since).setUsesChronometer(live)
        if (!live) return b.build()
        b.setDeleteIntent(hide(ctx))
        b.addAction(Notification.Action.Builder(Icon.createWithResource(ctx, ctx.applicationInfo.icon), "Hide", hide(ctx)).build())
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        if (Build.VERSION.SDK_INT >= 36) {
            b.setShortCriticalText(c.optString("chip"))
            b.extras.putBoolean(PROMOTE, true)
        }
        return b.build()
    }

    private fun open(ctx: Context): PendingIntent {
        val i = Intent(ctx, MyGoActivity::class.java).putExtra(NotificationActions.EXTRA_ID, ID).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(ctx, NOTE, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun hide(ctx: Context): PendingIntent =
        PendingIntent.getBroadcast(ctx, NOTE, Intent(ctx, LiveCardReceiver::class.java), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    private fun manager(ctx: Context) = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    private fun keyguard(ctx: Context) = ctx.getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager

    private fun power(ctx: Context) = ctx.getSystemService(Context.POWER_SERVICE) as PowerManager
}

/** Keeps the app and its link awake while agents work. It holds no wake lock. */
class LiveCardService : Service() {
    private val screen = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) = LiveCard.turned(applicationContext, i.action == Intent.ACTION_SCREEN_OFF)
    }

    override fun onBind(i: Intent?): IBinder? = null

    override fun onCreate() {
        val f = IntentFilter(Intent.ACTION_SCREEN_OFF)
        f.addAction(Intent.ACTION_SCREEN_ON)
        f.addAction(Intent.ACTION_USER_PRESENT)
        registerReceiver(screen, f)
    }

    override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
        LiveCard.ready(this)
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        unregisterReceiver(screen)
        LiveCard.gone(this)
    }
}

class LiveCardReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, i: Intent) = NotificationActions.deliver(ctx, LiveCard.ID, LiveCard.HIDE, "")
}
