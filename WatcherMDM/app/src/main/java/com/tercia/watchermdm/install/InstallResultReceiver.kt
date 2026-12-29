package com.tercia.watchermdm.install

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.util.Log

class InstallResultReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val sessionId = intent.getIntExtra(
            SilentInstaller.EXTRA_SESSION_ID,
            intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)
        )
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
        when (status) {
            PackageInstaller.STATUS_SUCCESS -> Log.d("WatcherInstall", "Instalación OK (session=$sessionId)")
            PackageInstaller.STATUS_PENDING_USER_ACTION ->
                Log.w("WatcherInstall", "Pide confirmación del usuario: ¿seguro que es Device Owner? (session=$sessionId)")
            else -> Log.e("WatcherInstall", "Falló ($status, session=$sessionId): $msg")
        }
        if (sessionId != -1) {
            SilentInstaller.completeSession(sessionId, InstallOutcome(status, msg))
        }
    }
}