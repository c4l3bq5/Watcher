package com.tercia.watchermdm.admin

import android.app.WallpaperManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Log
import com.tercia.watchermdm.diag.WatcherLogRing
import com.tercia.watchermdm.store.LocalStateStore
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import kotlin.math.max
import com.tercia.watchermdm.store.MdmVault

object WallpaperPolicyManager {

    private const val TAG = "WatcherWallpaper"
    private const val MAX_WALLPAPER_BYTES = 10 * 1024 * 1024 // 10 MB

    fun applyIfNeeded(
        context: Context,
        state: LocalStateStore,
        serverBaseUrl: String,
        rawUrl: String,
        expectedSha256: String,
        target: String
    ): Boolean = applyWithError(context, state, serverBaseUrl, rawUrl, expectedSha256, target) == null

    fun applyWithError(
        context: Context,
        state: LocalStateStore,
        serverBaseUrl: String,
        rawUrl: String,
        expectedSha256: String,
        target: String
    ): String? {
        if (rawUrl.isBlank()) return null

        val normalizedSha = expectedSha256.trim().lowercase()
        val cacheKey = if (normalizedSha.isNotEmpty()) "$normalizedSha|$target" else "$rawUrl|$target"
        if (state.appliedWallpaperSha256 == cacheKey) {
            return null
        }

        val resolvedUrl = resolveUrl(rawUrl, serverBaseUrl)
        if (resolvedUrl.isBlank()) {
            val msg = "No se pudo resolver URL de fondo de pantalla"
            Log.w(TAG, "$msg: $rawUrl")
            WatcherLogRing.log(context, TAG, "W", msg)
            return msg
        }

        return try {
            val bytes = downloadBytes(resolvedUrl)
            val actualSha = sha256Hex(bytes)
            if (normalizedSha.isNotEmpty() && !actualSha.equals(normalizedSha, ignoreCase = true)) {
                val msg = "SHA-256 inválido en wallpaper (esperado=${normalizedSha.take(12)} real=${actualSha.take(12)})"
                Log.e(TAG, msg)
                WatcherLogRing.log(context, TAG, "E", msg)
                return msg
            }

            val bitmap = decodeScaledBitmap(context, bytes)
                ?: return "No se pudo decodificar imagen de wallpaper".also {
                    Log.e(TAG, it)
                    WatcherLogRing.log(context, TAG, "E", it)
                }

            val wm = WallpaperManager.getInstance(context)
            val flags = when (target.trim().lowercase()) {
                "lock" -> WallpaperManager.FLAG_LOCK
                "home", "system" -> WallpaperManager.FLAG_SYSTEM
                else -> WallpaperManager.FLAG_LOCK or WallpaperManager.FLAG_SYSTEM
            }

            try {
                wm.setBitmap(bitmap, null, true, flags)
            } finally {
                bitmap.recycle()
            }

            state.appliedWallpaperSha256 = cacheKey
            Log.i(TAG, "Fondo de pantalla aplicado (target=$target, sha=${actualSha.take(12)})")
            WatcherLogRing.log(context, TAG, "I", "Wallpaper aplicado target=$target sha=${actualSha.take(12)}")
            null
        } catch (e: Exception) {
            val msg = "${e::class.java.simpleName}: ${WatcherLogRing.sanitize(e.message)}"
            Log.e(TAG, "Error aplicando fondo de pantalla desde $resolvedUrl: $msg", e)
            WatcherLogRing.log(context, TAG, "E", "Error wallpaper: $msg")
            msg
        }
    }

    private fun resolveUrl(rawUrl: String, serverUrl: String): String {
        val trimmed = rawUrl.trim()
        if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) return trimmed
        val base = serverUrl.trim().trimEnd('/')
        if (base.isEmpty()) return ""
        val path = if (trimmed.startsWith("/")) trimmed else "/$trimmed"
        return "$base$path"
    }

    private fun downloadBytes(urlStr: String): ByteArray {
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            connectTimeout = 10_000
            readTimeout = 20_000
            instanceFollowRedirects = true
        }
        try {
            val code = conn.responseCode
            if (code !in 200..299) {
                throw IllegalStateException("HTTP $code descargando wallpaper")
            }
            conn.inputStream.use { input ->
                val out = ByteArrayOutputStream()
                val buf = ByteArray(8192)
                var total = 0
                while (true) {
                    val n = input.read(buf)
                    if (n <= 0) break
                    total += n
                    if (total > MAX_WALLPAPER_BYTES) {
                        throw IllegalStateException("Wallpaper excede límite de $MAX_WALLPAPER_BYTES bytes")
                    }
                    out.write(buf, 0, n)
                }
                return out.toByteArray()
            }
        } finally {
            conn.disconnect()
        }
    }

    private fun decodeScaledBitmap(context: Context, bytes: ByteArray): Bitmap? {
        val dm = context.resources.displayMetrics
        val reqW = max(dm.widthPixels, 720)
        val reqH = max(dm.heightPixels, 1280)

        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null

        var sample = 1
        while (bounds.outWidth / (sample * 2) >= reqW && bounds.outHeight / (sample * 2) >= reqH) {
            sample *= 2
        }

        val decodeOpts = BitmapFactory.Options().apply { inSampleSize = sample }
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, decodeOpts)
    }

    private fun sha256Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes)
        return digest.joinToString("") { "%02x".format(it) }
    }
}