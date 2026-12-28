package dev.mygo

import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.ActivityNotFoundException
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.content.res.Configuration
import android.graphics.drawable.Icon
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.text.StaticLayout
import android.text.TextPaint
import android.util.TypedValue
import android.view.accessibility.AccessibilityManager
import android.util.Base64
import androidx.annotation.RequiresApi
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
                "lowered" -> {
                    reply.success(JSONObject().put("lowered", LiveCard.lowered(ctx)))
                    return
                }
                "raise" -> LiveCard.raise(PluginHost.activity ?: ctx)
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
    const val ASK = "tuios.live.ask"
    const val ANSWER = "tuios.live.answer"
    const val NOTE = 0x71f5
    /**
     * The work is silent, but not of low importance: Android puts that under Silent, closes it there
     * and can keep it off the lock screen.
     */
    private const val CHANNEL = "tuios.live.work"
    private const val ASKS = "tuios.live.asks"

    /** NotificationCompat.EXTRA_REQUEST_PROMOTED_ONGOING: the platform has the setter only from API 36.1. */
    private const val PROMOTE = "android.requestPromotedOngoing"
    private const val PROMOTION_SETTINGS = "android.settings.APP_NOTIFICATION_PROMOTION_SETTINGS"

    /** Android draws a plan of more segments as one bar in a color of its own. */
    private const val SEGMENTS = 10
    private const val ROOM = 4
    private const val READ = "Open tuios to read all of it."
    private const val CALLS = 5000

    private var card: JSONObject? = null
    private var tilly: Icon? = null
    private var waits = false
    private var calledUntil = 0L
    private var service: LiveCardService? = null

    @Synchronized
    fun start(ctx: Context, c: JSONObject) {
        card = c
        if (tilly == null) c.optString("face").takeIf { it.isNotEmpty() }?.let {
            val png = Base64.decode(it, Base64.DEFAULT)
            tilly = Icon.createWithData(png, 0, png.size)
        }
        c.remove("face")
        manager(ctx).cancel(ID, NOTE)
        ctx.startForegroundService(Intent(ctx, LiveCardService::class.java))
    }

    /** While the screen is off, a change that is not urgent waits until someone can see it. */
    @Synchronized
    fun update(ctx: Context, c: JSONObject) {
        if (card == null) return
        card = c
        if (service == null) return
        waits = !c.optBoolean("urgent") && !c.has("alert") && !power(ctx).isInteractive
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

    /** The person, or the maker of the device, turned the live notifications of the app off. */
    fun lowered(ctx: Context): Boolean = Build.VERSION.SDK_INT >= 36 && !manager(ctx).canPostPromotedNotifications()

    /** Opens the switch for live notifications, or the page of all notifications where a device lacks it. */
    fun raise(from: Context) {
        val page = { action: String -> Intent(action).putExtra(Settings.EXTRA_APP_PACKAGE, from.packageName).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) }
        try {
            from.startActivity(page(PROMOTION_SETTINGS))
        } catch (e: ActivityNotFoundException) {
            from.startActivity(page(Settings.ACTION_APP_NOTIFICATION_SETTINGS))
        }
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
        val locked = keyguard(s).isDeviceLocked
        if (c != null) call(s.applicationContext, c, locked)
        val n = build(s, c ?: JSONObject().put("title", "tuios"), true, locked)
        if (Build.VERSION.SDK_INT >= 29) s.startForeground(NOTE, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE) else s.startForeground(NOTE, n)
        c?.remove("alert")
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

    /**
     * A card that calls comes down closed over the screen, with its buttons and one line of the command.
     * Until it is away, Allow is there only when that line has all of the command.
     */
    private fun call(ctx: Context, c: JSONObject, locked: Boolean) {
        if (!c.has("alert") || locked) return
        val am = ctx.getSystemService(Context.ACCESSIBILITY_SERVICE) as AccessibilityManager
        val shown = if (Build.VERSION.SDK_INT >= 29) am.getRecommendedTimeoutMillis(CALLS, AccessibilityManager.FLAG_CONTENT_CONTROLS) else CALLS
        calledUntil = SystemClock.elapsedRealtime() + shown + CALLS
        Handler(Looper.getMainLooper()).postDelayed({ settle(ctx) }, shown + CALLS + 100L)
    }

    @Synchronized
    private fun settle(ctx: Context) {
        if (card != null && service != null && SystemClock.elapsedRealtime() >= calledUntil) post(ctx, keyguard(ctx).isDeviceLocked)
    }

    private fun post(ctx: Context, locked: Boolean) {
        card?.let {
            call(ctx, it, locked)
            manager(ctx).notify(NOTE, build(ctx, it, true, locked))
            it.remove("alert")
        }
    }

    private fun build(ctx: Context, c: JSONObject, live: Boolean, locked: Boolean): Notification {
        val nm = manager(ctx)
        if (nm.getNotificationChannel(ASKS) == null) {
            val ch = NotificationChannel(CHANNEL, "Agents at work", NotificationManager.IMPORTANCE_DEFAULT)
            ch.setShowBadge(false)
            ch.setSound(null, null)
            ch.enableVibration(false)
            nm.createNotificationChannel(ch)
            nm.createNotificationChannel(NotificationChannel(ASKS, "Questions on the live card", NotificationManager.IMPORTANCE_HIGH))
        }
        val given = c.optString(if (locked) "short" else "body")
        val shows = !locked || c.optBoolean("full")
        val first = c.optJSONArray("agents")?.optJSONObject(0)
        val ask = first?.optJSONObject("ask")
        val one = c.optString("look") != "list"
        val asks = first?.optString("state") == "needs"
        val command = ask?.optString("command").orEmpty()
        val lines = given.lines()
        val at = if (one) 1 else 0
        val whole = command.isNotEmpty() && lines.getOrNull(at).orEmpty().contains(command) && rows(ctx, lines.take(at + 1).joinToString("\n")) <= ROOM
        val long = shows && asks && at < lines.size && (ask?.optBoolean("long") == true || command.isNotEmpty() && !whole)
        val body = if (long) (lines.take(at) + start(ctx, lines[at]) + READ + lines.drop(at + 1)).joinToString("\n") else given
        val closed = if (asks && shows && at < lines.size && (long || whole)) body.lines().drop(at).joinToString("\n") else body
        val sure = whole && (locked || SystemClock.elapsedRealtime() >= calledUntil || rows(ctx, lines[at]) == 1)
        val single = one || c.optJSONArray("agents")?.optJSONObject(1)?.optString("state") != "needs"
        val b = Notification.Builder(ctx, if (asks && live) ASKS else CHANNEL)
            .setSmallIcon(NotificationActions.smallIcon(ctx))
            .setContentTitle(c.optString("title"))
            .setContentText(inRow(closed))
            .setStyle(Notification.BigTextStyle().bigText(body))
            .setContentIntent(open(ctx))
            .setOnlyAlertOnce(!c.has("alert"))
            .setOngoing(live)
            .setAutoCancel(!live)
            .setCategory(if (live) Notification.CATEGORY_PROGRESS else Notification.CATEGORY_STATUS)
        when {
            c.optBoolean("hidden") -> b.setVisibility(Notification.VISIBILITY_SECRET)
            shows && !c.optBoolean("full") -> b.setVisibility(Notification.VISIBILITY_PRIVATE).setPublicVersion(build(ctx, c, live, true))
            else -> b.setVisibility(Notification.VISIBILITY_PUBLIC)
        }
        if (shows && c.optString("look") == "tilly") tilly?.let { b.setLargeIcon(it) }
        val since = if (one && asks) first!!.optLong("since") else c.optLong("since")
        b.setShowWhen(since > 0)
        if (since > 0) b.setWhen(since)
        val alone = one || c.optJSONArray("agents")?.length() == 1
        val sub = listOf(if (alone) first?.optString("where").orEmpty() else "", c.optString("side")).filter { it.isNotEmpty() }
        if (sub.isNotEmpty()) b.setSubText(sub.joinToString(", "))
        if (!live) return b.build()
        b.setDeleteIntent(hide(ctx))
        val buttons = if (shows && single && ask != null && ask.optString("note").isEmpty()) answers(ctx, ask, locked, sure) else emptyMap()
        buttons["deny"]?.let { b.addAction(it) }
        b.addAction(Notification.Action.Builder(Icon.createWithResource(ctx, ctx.applicationInfo.icon), "Hide", hide(ctx)).build())
        buttons["allow"]?.let { b.addAction(it) }
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        if (Build.VERSION.SDK_INT >= 36) {
            if (shows && one && !asks) progress(ctx, c, first)?.let {
                val over = first?.optString("state") in setOf("ended", "stopped")
                b.setContentText(inRow(body.lineSequence().take(if (over) 1 else 2).joinToString("\n"))).setStyle(it)
            }
            if (shows) b.setShortCriticalText(c.optString("chip"))
            b.extras.putBoolean(PROMOTE, true)
        }
        return b.build()
    }

    /** A closed card shows its lines in one row, and Android puts only a space between them. */
    private fun inRow(text: String): String =
        text.lines().filter { it.isNotEmpty() }.reduceOrNull { row, line -> row + (if (row.last() in ".?!") " " else " · ") + line }.orEmpty()

    /** An open card has room for four lines and cuts the rest without a sign. */
    private fun rows(ctx: Context, text: String): Int = laid(ctx, text).lineCount

    /** The first two lines of a command, so that the card has room to say where all of it is. */
    private fun start(ctx: Context, text: String): String {
        val l = laid(ctx, text)
        return if (l.lineCount <= 2) text else text.take(l.getLineEnd(1) - 2).trimEnd().trimEnd('…') + "…"
    }

    /** The width is a little less than the text has on a phone, and much less than on a tablet: in doubt a command does not fit. */
    private fun laid(ctx: Context, text: String): StaticLayout {
        val m = ctx.resources.displayMetrics
        val paint = TextPaint().apply { textSize = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, 14f, m) }
        val width = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, minOf(ctx.resources.configuration.smallestScreenWidthDp, 480) - 136f, m)
        return StaticLayout.Builder.obtain(text, 0, text.length, paint, width.toInt()).build()
    }

    /** The plan as one segment for each step, or as one bar when it has more steps than Android draws. */
    @RequiresApi(36)
    private fun progress(ctx: Context, c: JSONObject, first: JSONObject?): Notification.ProgressStyle? {
        val plan = first?.optJSONObject("plan") ?: return null
        val total = plan.optInt("total")
        if (c.optString("look") != "task" || total <= 0) return null
        val dark = ctx.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES
        val color = when {
            c.optBoolean("grey") -> if (dark) 0xff7aa5ff else 0xff2f63e6
            else -> if (dark) 0xffb8a1f5 else 0xff795bce
        }.toInt()
        val style = Notification.ProgressStyle().setStyledByProgress(true).setProgress(plan.optInt("done"))
        val parts = if (total > SEGMENTS) 1 else total
        repeat(parts) { style.addProgressSegment(Notification.ProgressStyle.Segment(total / parts).setColor(color)) }
        return style
    }

    /**
     * Before Android 12 no button can ask for an unlock, so a locked screen does not get one that needs it.
     * Allow is there only while the text shows all of the command. It comes last, so that no other
     * button moves when it comes later.
     */
    private fun answers(ctx: Context, ask: JSONObject, locked: Boolean, whole: Boolean): Map<String, Notification.Action> {
        val may = ask.optJSONArray("may") ?: return emptyMap()
        val given = (0 until may.length()).map { may.getString(it) }.filter { it != "allow" || whole }
        val unlock = !ask.optBoolean("unlocked")
        if (locked && unlock && Build.VERSION.SDK_INT < 31) return emptyMap()
        return listOf("deny" to "Reject", "allow" to "Allow once").filter { it.first in given }.associate { (answer, title) ->
            val id = ask.getString("id")
            val i = Intent(ctx, LiveCardReceiver::class.java).setAction("$answer|$id").putExtra(ASK, id).putExtra(ANSWER, answer)
            val pi = PendingIntent.getBroadcast(ctx, NOTE, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val b = Notification.Action.Builder(Icon.createWithResource(ctx, ctx.applicationInfo.icon), title, pi)
            if (unlock && Build.VERSION.SDK_INT >= 31) b.setAuthenticationRequired(true)
            answer to b.build()
        }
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
    override fun onReceive(ctx: Context, i: Intent) {
        val ask = i.getStringExtra(LiveCard.ASK)
        val answer = i.getStringExtra(LiveCard.ANSWER)
        if (ask == null || answer == null) {
            NotificationActions.deliver(ctx, LiveCard.ID, LiveCard.HIDE, "")
            return
        }
        val held = goAsync()
        Handler(Looper.getMainLooper()).postDelayed({ held.finish() }, 9000)
        NotificationActions.deliver(ctx, LiveCard.ID, answer, ask)
        if (!NotificationActions.goStarted) HostImpl.startHeadless(ctx.applicationContext)
    }
}