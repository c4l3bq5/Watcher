package com.tercia.watchermdm.install

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import java.io.File
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

data class InstallOutcome(
    val status: Int,
    val message: String?
) {
    val isSuccess: Boolean get() = status == PackageInstaller.STATUS_SUCCESS
}

class SilentInstaller(private val context: Context) {

    fun install(apks: List<File>, packageName: String? = null) {
        commitSession(apks, packageName)
    }

    fun installAndWait(
        apks: List<File>,
        packageName: String? = null,
        timeoutMs: Long = DEFAULT_INSTALL_TIMEOUT_MS
    ): InstallOutcome {
        val future = CompletableFuture<InstallOutcome>()
        var sessionId = -1
        return try {
            sessionId = commitSession(apks, packageName) { id ->
                pendingSessions[id] = future
            }
            future.get(timeoutMs, TimeUnit.MILLISECONDS)
        } catch (e: TimeoutException) {
            InstallOutcome(PackageInstaller.STATUS_FAILURE, "install_timeout_after_${timeoutMs}ms")
        } finally {
            if (sessionId != -1) {
                pendingSessions.remove(sessionId)
            }
        }
    }

    private fun commitSession(
        apks: List<File>,
        packageName: String?,
        onBeforeCommit: ((Int) -> Unit)? = null
    ): Int {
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
                val intent = Intent(context, InstallResultReceiver::class.java).apply {
                    putExtra(EXTRA_SESSION_ID, id)
                }
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
                val pi = PendingIntent.getBroadcast(context, id, intent, flags)
                onBeforeCommit?.invoke(id)
                session.commit(pi.intentSender)
            }
            return id
        } catch (e: Exception) {
            pendingSessions.remove(id)
            installer.abandonSession(id)
            throw e
        }
    }

    companion object {
        const val EXTRA_SESSION_ID = "com.tercia.watchermdm.install.EXTRA_SESSION_ID"
        private const val DEFAULT_INSTALL_TIMEOUT_MS = 120_000L
        private val pendingSessions = ConcurrentHashMap<Int, CompletableFuture<InstallOutcome>>()

        internal fun completeSession(sessionId: Int, outcome: InstallOutcome) {
            pendingSessions.remove(sessionId)?.complete(outcome)
        }
    }
}