package com.tercia.watchermdm.sync

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.tercia.watchermdm.store.MdmVault
import android.os.PowerManager
import com.tercia.watchermdm.launcher.LauncherActivity
import com.tercia.watchermdm.store.LocalStateStore

/**
 * Android mata el proceso de la app cuando ésta se actualiza a sí misma, así que el
 * servicio de sincronización (y su stream SSE) mueren con él. Este receiver vuelve a
 * lanzarlo en cuanto termina la actualización del paquete.
 */
class PackageReplacedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        if (!MdmVault(context).isEnrolled) {
            Log.d(TAG, "MY_PACKAGE_REPLACED recibido pero el equipo no está enrolado; nada que relanzar")
            return
        }
        Log.i(TAG, "WatcherMDM auto-actualizado; relanzando la sincronización")
        MdmSyncService.start(context, syncNow = true)
        val state = LocalStateStore(context)
        val pm = context.getSystemService(Context.POWER_SERVICE) as PowerManager
        if (state.customLauncherEnabled && state.launcherWasForeground && pm.isInteractive) {
            val homeIntent = Intent(context, LauncherActivity::class.java).apply {
                addFlags(
                    Intent.FLAG_ACTIVITY_NEW_TASK or
                            Intent.FLAG_ACTIVITY_CLEAR_TOP or
                            Intent.FLAG_ACTIVITY_SINGLE_TOP
                )
            }
            runCatching { context.startActivity(homeIntent) }
                .onSuccess { Log.i(TAG, "Launcher corporativo relanzado tras OTA") }
                .onFailure { Log.w(TAG, "No se pudo relanzar LauncherActivity tras OTA", it) }
        }
    }

    companion object {
        private const val TAG = "WatcherSelfUpdate"
    }
}
