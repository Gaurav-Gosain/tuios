package dev.mygo

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.Uri
import android.os.Bundle
import org.json.JSONObject
import java.net.NetworkInterface

/** The interfaces and the default route for the tailnet node, and the page to sign in at. */
class DevNetPlugin : MyGoPlugin {
    private var watching = false
    private var route = ""

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "interfaces" -> reply.success(interfaces())
            "watch" -> {
                watch()
                reply.success(null)
            }
            "open" -> open(args.optString("url"), reply)
            "back" -> {
                val a = PluginHost.activity
                if (a != null) {
                    a.startActivity(Intent(a, a.javaClass).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
                }
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun open(url: String, reply: PluginReply) {
        val a = PluginHost.activity
        val uri = Uri.parse(url)
        if (a == null || uri.scheme != "https" && uri.scheme != "http") {
            reply.failure(PluginFailure("NoPage", "the page cannot open now"))
            return
        }
        val tab = Bundle()
        tab.putBinder("android.support.customtabs.extra.SESSION", null)
        try {
            a.startActivity(Intent(Intent.ACTION_VIEW, uri).putExtras(tab))
            reply.success(null)
        } catch (e: ActivityNotFoundException) {
            reply.failure(PluginFailure("NoBrowser", "this device has no browser"))
        }
    }

    private fun watch() {
        if (watching) {
            PluginHost.emit("tuiosdevnet", "route", route)
            return
        }
        watching = true
        val cm = PluginHost.context.getSystemService(ConnectivityManager::class.java) ?: return
        cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
            override fun onLinkPropertiesChanged(network: Network, link: LinkProperties) = say(link.interfaceName ?: "")
            override fun onLost(network: Network) = say("")
        })
    }

    private fun say(name: String) {
        route = name
        PluginHost.emit("tuiosdevnet", "route", name)
    }

    private fun interfaces(): String {
        val out = StringBuilder()
        val all = runCatching { NetworkInterface.getNetworkInterfaces()?.toList() }.getOrNull() ?: return ""
        for (n in all) {
            runCatching {
                val line = StringBuilder()
                line.append(n.name).append(' ').append(n.index).append(' ').append(n.mtu)
                for (flag in listOf(n.isUp, n.supportsMulticast(), n.isLoopback, n.isPointToPoint, n.supportsMulticast())) line.append(' ').append(flag)
                line.append(" |")
                for (i in n.interfaceAddresses) {
                    val host = i.address?.hostAddress?.substringBefore('%') ?: continue
                    line.append(' ').append(host).append('/').append(i.networkPrefixLength)
                }
                out.append(line).append('\n')
            }
        }
        return out.toString()
    }
}
