package com.tercia.watchermdm.diag

import android.content.Context
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

/**
 * Registro circular en almacenamiento privado de la app (sin permisos especiales ni adb/logcat).
 * Mantiene hasta 2 archivos de 64 KB (~128 KB en total) saneando tokens y query strings.
 */
object WatcherLogRing {

    private const val FILE_CURRENT = "watcher_ring.log"
    private const val FILE_PREV = "watcher_ring.prev.log"
    private const val MAX_FILE_BYTES = 64 * 1024L
    private const val MAX_LINE_CHARS = 320

    private val lock = Any()
    private val bearerRegex = Regex("""(?i)\bBearer\s+[A-Za-z0-9._\-+/=]+""")
    private val queryUrlRegex = Regex("""(https?://[^\s?#]+)\?[^\s#]+""")
    private val tokenParamRegex = Regex("""(?i)\b(token|enrollmentToken|enrollment_token|deviceToken|password|secret)=([^\s&]+)""")

    fun sanitize(raw: String?): String {
        if (raw.isNullOrBlank()) return ""
        var clean = raw.replace('\r', ' ').replace('\n', ' ').trim()
        clean = bearerRegex.replace(clean, "Bearer [REDACTED]")
        clean = queryUrlRegex.replace(clean) { mr -> "${mr.groupValues[1]}?[REDACTED]" }
        clean = tokenParamRegex.replace(clean) { mr -> "${mr.groupValues[1]}=[REDACTED]" }
        return if (clean.length > MAX_LINE_CHARS) clean.take(MAX_LINE_CHARS - 1) + "…" else clean
    }

    fun log(context: Context, tag: String, level: String, message: String) {
        val appCtx = context.applicationContext ?: context
        val line = "${formatTimestamp()} $level/$tag: ${sanitize(message)}\n"
        synchronized(lock) {
            runCatching {
                val cur = File(appCtx.filesDir, FILE_CURRENT)
                if (cur.exists() && cur.length() >= MAX_FILE_BYTES) {
                    val prev = File(appCtx.filesDir, FILE_PREV)
                    if (prev.exists()) prev.delete()
                    cur.renameTo(prev)
                }
                cur.appendText(line, Charsets.UTF_8)
            }
        }
    }

    fun readRecentLogs(context: Context, maxBytes: Int = 96 * 1024): String {
        val appCtx = context.applicationContext ?: context
        synchronized(lock) {
            return runCatching {
                val prev = File(appCtx.filesDir, FILE_PREV)
                val cur = File(appCtx.filesDir, FILE_CURRENT)
                val combined = buildString {
                    if (prev.exists()) append(prev.readText(Charsets.UTF_8))
                    if (cur.exists()) append(cur.readText(Charsets.UTF_8))
                }
                val bytes = combined.toByteArray(Charsets.UTF_8)
                if (bytes.size <= maxBytes) {
                    combined
                } else {
                    val tail = String(bytes, bytes.size - maxBytes, maxBytes, Charsets.UTF_8)
                    val firstNewline = tail.indexOf('\n')
                    if (firstNewline >= 0 && firstNewline + 1 < tail.length) {
                        tail.substring(firstNewline + 1)
                    } else {
                        tail
                    }
                }
            }.getOrDefault("")
        }
    }

    private fun formatTimestamp(): String {
        val sdf = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss.SSS'Z'", Locale.US)
        sdf.timeZone = TimeZone.getTimeZone("UTC")
        return sdf.format(Date())
    }
}
