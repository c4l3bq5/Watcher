package com.tercia.watchermdm.install

import android.content.Context
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.os.Build
import android.util.Log
import com.tercia.watchermdm.data.DohHttpClient
import com.tercia.watchermdm.store.MdmVault
import okhttp3.Request
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.util.concurrent.TimeUnit

/**
 * Auto-actualización del agente: descarga `watcher-latest.apk` desde el backend,
 * verifica el SHA-256 declarado por el servidor y lanza la instalación silenciosa
 * del propio paquete (válido porque el equipo es Device Owner).
 *
 * Tras instalar, Android reinicia el proceso: PackageReplacedReceiver
 * (MY_PACKAGE_REPLACED) relanza MdmSyncService para que el equipo reporte la nueva
 * versión y el backend deje de encolarle órdenes de actualización.
 */
class WatcherSelfUpdater(private val context: Context) {

    private val vault = MdmVault(context)

    fun downloadAndInstall(path: String, expectedSha256: String): File {
        val baseUrl = vault.serverUrl ?: throw IOException("dispositivo no enrolado (sin serverUrl)")
        val url = baseUrl.trimEnd('/') + if (path.startsWith("/")) path else "/$path"
        val target = File(context.cacheDir, TARGET_FILE)
        if (target.exists()) target.delete()

        val client = DohHttpClient.sharedClient.newBuilder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(120, TimeUnit.SECONDS)
            .callTimeout(0, TimeUnit.MILLISECONDS)
            .build()

        try {
            client.newCall(
                Request.Builder()
                    .url(url)
                    .header("Cache-Control", "no-cache")
                    .get()
                    .build()
            ).execute().use { resp ->
                if (!resp.isSuccessful) throw IOException("descarga fallida: HTTP ${resp.code}")
                val body = resp.body ?: throw IOException("respuesta sin cuerpo")
                val digest = MessageDigest.getInstance("SHA-256")
                body.byteStream().use { input ->
                    target.outputStream().use { out ->
                        val buf = ByteArray(64 * 1024)
                        while (true) {
                            val n = input.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            digest.update(buf, 0, n)
                        }
                        out.flush()
                    }
                }
                val actual = digest.digest().joinToString("") { "%02x".format(it) }
                val esperado = expectedSha256.trim()
                if (esperado.isNotEmpty() && !actual.equals(esperado, ignoreCase = true)) {
                    throw IOException("SHA-256 no coincide (esperado=$esperado real=$actual)")
                }
                Log.i(TAG, "APK descargado y verificado: ${target.length()} bytes sha256=$actual")
            }

            // SilentInstaller ya copia todos los bytes a la sesión de PackageInstaller antes de commit()
            SilentInstaller(context).install(listOf(target), context.packageName)
            return target
        } finally {
            if (target.exists()) target.delete()
        }
    }

    /** true si el paquete instalado ya alcanzó (o supera) la versión objetivo. */
    fun isUpToDate(versionCode: Long): Boolean {
        if (versionCode <= 0) return false
        return installedVersionCode() >= versionCode
    }

    @Suppress("DEPRECATION")
    private fun installedVersionCode(): Long = try {
        val info: PackageInfo = context.packageManager.getPackageInfo(context.packageName, 0)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            info.longVersionCode
        } else {
            info.versionCode.toLong()
        }
    } catch (e: PackageManager.NameNotFoundException) {
        Log.w(TAG, "No se pudo leer la versión instalada: ${e.message}")
        0L
    }

    companion object {
        private const val TAG = "WatcherSelfUpdate"
        private const val TARGET_FILE = "watcher-self-update.apk"
    }
}