package com.tercia.watchermdm.install

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.util.Log

class InstallResultReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
        when (status) {
            PackageInstaller.STATUS_SUCCESS -> Log.d("WatcherInstall", "Instalación OK")
            PackageInstaller.STATUS_PENDING_USER_ACTION ->
                Log.w("WatcherInstall", "Pide confirmación del usuario: ¿seguro que es Device Owner?")
            else -> Log.e("WatcherInstall", "Falló ($status): $msg")
        }
    }
}