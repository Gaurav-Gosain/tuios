package dev.mygo

import android.content.Context
import android.media.AudioDeviceCallback
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import org.json.JSONObject

internal class MicrophoneWatch {
    private val main = Handler(Looper.getMainLooper())
    private val audio get() = PluginHost.context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    private val power get() = PluginHost.context.getSystemService(Context.POWER_SERVICE) as PowerManager
    private var active = false
    private var devices = emptySet<Int>()

    private fun routes() = audio.getDevices(AudioManager.GET_DEVICES_ALL).map { it.id }.toSet()

    private val changes = object : AudioDeviceCallback() {
        override fun onAudioDevicesAdded(added: Array<AudioDeviceInfo>) = checkRoutes()
        override fun onAudioDevicesRemoved(removed: Array<AudioDeviceInfo>) = checkRoutes()
    }

    private fun checkRoutes() {
        if (active && routes() != devices) interrupt()
    }

    private fun interrupt() {
        stop()
        PluginHost.emit("tuiosmedia", "interrupted", JSONObject())
    }

    private val check = object : Runnable {
        override fun run() {
            if (!active) return
            if (!available()) interrupt() else main.postDelayed(this, 200)
        }
    }

    private fun available() = power.isInteractive && audio.mode == AudioManager.MODE_NORMAL &&
        PluginHost.activity?.hasWindowFocus() == true

    fun start(): Boolean {
        stop()
        if (!available()) return false
        devices = routes()
        audio.registerAudioDeviceCallback(changes, main)
        active = true
        main.postDelayed(check, 200)
        return true
    }

    fun stop() {
        if (!active) return
        active = false
        main.removeCallbacks(check)
        audio.unregisterAudioDeviceCallback(changes)
    }
}
