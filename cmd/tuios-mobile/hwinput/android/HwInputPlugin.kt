package dev.mygo

import android.content.ComponentCallbacks
import android.content.res.Configuration
import android.hardware.input.InputManager
import android.os.Handler
import android.os.Looper
import android.view.InputDevice
import org.json.JSONObject

/** FF1: a hardware keyboard, a mouse or trackpad, and multi-window, for the app's layout. */
class HwInputPlugin : MyGoPlugin {
    private var started = false
    private var last = ""

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "start" -> {
                if (!started) {
                    started = true
                    listen()
                }
                val f = facts()
                last = f.toString()
                reply.success(f)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun listen() {
        val ctx = PluginHost.context
        ctx.registerComponentCallbacks(object : ComponentCallbacks {
            override fun onConfigurationChanged(newConfig: Configuration) = changed()
            @Deprecated("Deprecated in Java")
            override fun onLowMemory() {}
        })
        val im = ctx.getSystemService(InputManager::class.java)
        im.registerInputDeviceListener(object : InputManager.InputDeviceListener {
            override fun onInputDeviceAdded(deviceId: Int) = changed()
            override fun onInputDeviceRemoved(deviceId: Int) = changed()
            override fun onInputDeviceChanged(deviceId: Int) = changed()
        }, Handler(Looper.getMainLooper()))
    }

    private fun changed() {
        val f = facts()
        val s = f.toString()
        if (s != last) {
            last = s
            PluginHost.emit("tuioshwinput", "facts", f)
        }
    }

    private fun facts(): JSONObject {
        val ctx = PluginHost.context
        val conf = ctx.resources.configuration
        var keyboard = conf.keyboard == Configuration.KEYBOARD_QWERTY &&
            conf.hardKeyboardHidden != Configuration.HARDKEYBOARDHIDDEN_YES
        var pointer = false
        for (id in InputDevice.getDeviceIds()) {
            val d = InputDevice.getDevice(id) ?: continue
            if (d.isVirtual) continue
            val src = d.sources
            if (src and InputDevice.SOURCE_MOUSE == InputDevice.SOURCE_MOUSE ||
                src and InputDevice.SOURCE_TOUCHPAD == InputDevice.SOURCE_TOUCHPAD ||
                src and InputDevice.SOURCE_MOUSE_RELATIVE == InputDevice.SOURCE_MOUSE_RELATIVE) pointer = true
            if (d.keyboardType == InputDevice.KEYBOARD_TYPE_ALPHABETIC && src and InputDevice.SOURCE_KEYBOARD == InputDevice.SOURCE_KEYBOARD) keyboard = true
        }
        val multi = PluginHost.activity?.isInMultiWindowMode ?: false
        val f = JSONObject()
        f.put("keyboard", keyboard)
        f.put("pointer", pointer)
        f.put("multi_window", multi)
        f.put("model", android.os.Build.MODEL)
        return f
    }
}
