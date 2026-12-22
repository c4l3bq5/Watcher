package com.tercia.watchermdm.install

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import java.io.File

class SilentInstaller(private val context: Context) {

    fun install(apks: List<File>, packageName: String? = null) {
        require(apks.isNotEmpty()) { "La lista de APKs no puede estar vacía" }

        val installer = context.packageManager.packageInstaller
        val totalBytes = apks.sumOf { it.length() }

        val params = PackageInstaller.SessionParams(
            PackageInstaller.SessionParams.MODE_FULL_INSTALL
        ).apply {
            if (!packageName.isNullOrBlank()) {
                setAppPackageName(packageName)
            }
            if (totalBytes > 0L) {
                setSize(totalBytes)
            }
        }

        val id = installer.createSession(params)
        try {
            installer.openSession(id).use { session ->
                apks.forEach { f ->
                    f.inputStream().use { input ->
                        session.openWrite(f.name, 0, f.length()).use { out ->
                            input.copyTo(out)
                            session.fsync(out)
                        }
                    }
                }
                val intent = Intent(context, InstallResultReceiver::class.java)
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
                val pi = PendingIntent.getBroadcast(context, id, intent, flags)
                session.commit(pi.intentSender)
            }
        } catch (e: Exception) {
            installer.abandonSession(id)
            throw e
        }
    }
}