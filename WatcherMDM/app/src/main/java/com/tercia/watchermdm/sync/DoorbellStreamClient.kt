package com.tercia.watchermdm.sync

import android.content.Context
import android.util.Log
import com.tercia.watchermdm.diag.WatcherLogRing
import com.tercia.watchermdm.net.MdmApiClient
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import okhttp3.Call
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.locks.ReentrantLock
import kotlin.math.min
import kotlin.random.Random

class DoorbellStreamClient(
    private val vault: MdmVault,
    private val api: MdmApiClient,
    private val onWake: (reason: String) -> Unit,
    private val onConnected: () -> Unit,
    private val context: Context? = null,
    private val state: LocalStateStore? = null
) {

    private val lifecycleLock = Any()
    private val sleepLock = ReentrantLock()
    private val wakeCondition = sleepLock.newCondition()

    private val running = AtomicBoolean(false)
    private val reconnectRequested = AtomicBoolean(false)
    private val resetBackoff = AtomicBoolean(false)

    @Volatile
    private var activeCall: Call? = null

    @Volatile
    private var serverRetryMs: Long = DEFAULT_RETRY_MS

    private var workerThread: Thread? = null

    fun startIfNeeded() {
        synchronized(lifecycleLock) {
            if (running.get() && workerThread?.isAlive == true) return
            running.set(true)
            reconnectRequested.set(false)
            resetBackoff.set(false)
            workerThread = Thread(::runLoop, "watcher-doorbell-sse").apply {
                isDaemon = true
                start()
            }
        }
    }

    fun forceReconnect(reason: String) {
        if (!running.get()) return
        Log.i(TAG, "Forzando reconexión SSE ($reason)")
        reconnectRequested.set(true)
        resetBackoff.set(true)
        activeCall?.cancel()
        signalWake()
    }

    fun stop() {
        val threadToJoin: Thread?
        synchronized(lifecycleLock) {
            running.set(false)
            reconnectRequested.set(false)
            activeCall?.cancel()
            signalWake()
            threadToJoin = workerThread
            workerThread = null
        }
        threadToJoin?.interrupt()
    }

    private fun runLoop() {
        var attempt = 0
        while (running.get()) {
            reconnectRequested.set(false)

            val baseUrl = vault.serverUrl
            val token = vault.deviceToken
            if (baseUrl.isNullOrBlank() || token.isNullOrBlank()) {
                Log.w(TAG, "Sin credenciales enroladas; esperando antes de reintentar SSE")
                sleepInterruptible(UNENROLLED_WAIT_MS)
                continue
            }

            var connectedAtNanos = 0L
            var authRejected = false
            val call = api.newStreamCall(baseUrl, token)
            activeCall = call

            try {
                call.execute().use { resp ->
                    if (!resp.isSuccessful) {
                        if (resp.code == 401) {
                            authRejected = true
                            Log.e(TAG, "Stream rechazado (401); pausando reintentos rápidos")
                            recordSse("http_401", "Stream rechazado (401)")
                        } else {
                            Log.w(TAG, "Stream HTTP ${resp.code}; se reintentará con backoff")
                            recordSse("http_error", "HTTP ${resp.code}")
                        }
                        return@use
                    }

                    val contentType = resp.header("Content-Type").orEmpty()
                    if (!contentType.contains("text/event-stream", ignoreCase = true)) {
                        Log.w(TAG, "Content-Type inesperado en SSE: '$contentType'")
                        return@use
                    }

                    connectedAtNanos = System.nanoTime()
                    val reader = resp.body?.charStream()?.buffered() ?: return@use

                    var currentEvent = ""
                    val dataBuilder = StringBuilder()

                    while (running.get() && !reconnectRequested.get()) {
                        val line = reader.readLine() ?: break
                        if (line.isEmpty()) {
                            if (dataBuilder.isNotEmpty() || currentEvent == "sync") {
                                val rawData = dataBuilder.toString().trim()
                                val eventName = currentEvent.ifEmpty { "message" }
                                dataBuilder.setLength(0)
                                currentEvent = ""
                                handleEvent(eventName, rawData)
                            } else {
                                currentEvent = ""
                            }
                            continue
                        }
                        if (line.startsWith(":")) {
                            val comment = line.substring(1).trim()
                            if (comment == "connected") {
                                Log.i(TAG, "Stream SSE conectado")
                                recordSse("connected", "Stream SSE conectado")
                                onConnected()
                            }
                            continue
                        }

                        val colonIdx = line.indexOf(':')
                        val field = if (colonIdx == -1) line else line.substring(0, colonIdx)
                        val value = if (colonIdx == -1) "" else line.substring(colonIdx + 1).removePrefix(" ")
                        when (field) {
                            "event" -> currentEvent = value
                            "data" -> {
                                if (dataBuilder.isNotEmpty()) dataBuilder.append('\n')
                                dataBuilder.append(value)
                            }
                            "retry" -> {
                                value.toLongOrNull()?.let { ms ->
                                    serverRetryMs = ms.coerceIn(2_000L, 60_000L)
                                }
                            }
                        }
                    }
                }
            } catch (e: IOException) {
                if (running.get() && !reconnectRequested.get()) {
                    Log.w(TAG, "Stream SSE desconectado: ${e.message}")
                }
            } catch (e: Exception) {
                if (running.get() && !reconnectRequested.get()) {
                    Log.w(TAG, "Error inesperado en stream SSE: ${e.message}")
                }
            } finally {
                if (activeCall === call) {
                    activeCall = null
                }
            }

            if (!running.get()) break

            if (resetBackoff.getAndSet(false)) {
                attempt = 0
                if (reconnectRequested.get()) {
                    continue
                }
            }

            if (authRejected) {
                sleepInterruptible(AUTH_BACKOFF_MS)
                continue
            }

            val aliveMs = if (connectedAtNanos > 0L) {
                TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - connectedAtNanos)
            } else {
                0L
            }

            if (aliveMs >= STABLE_CONNECTION_MS) {
                attempt = 0
            } else {
                attempt = (attempt + 1).coerceAtMost(MAX_BACKOFF_ATTEMPT)
            }

            val delayMs = computeBackoffMs(attempt)
            Log.i(TAG, "Reconectando SSE en ${delayMs}ms (attempt=$attempt, aliveMs=$aliveMs)")
            sleepInterruptible(delayMs)
        }
        Log.i(TAG, "Loop Doorbell SSE detenido")
    }

    private fun handleEvent(event: String, rawData: String) {
        if (event != "sync") return
        val reason = try {
            if (rawData.isNotBlank()) JSONObject(rawData).optString("reason", "sync") else "sync"
        } catch (_: Exception) {
            "sync"
        }
        Log.i(TAG, "Timbre SSE recibido (reason=$reason)")
        recordSse("sync", "reason=$reason")
        onWake(reason)
    }

    private fun recordSse(event: String, detail: String) {
        state?.recordSseEvent(event, detail)
        context?.let { WatcherLogRing.log(it, TAG, "I", "$event: $detail") }
    }

    private fun computeBackoffMs(attempt: Int): Long {
        if (attempt == 0) {
            return serverRetryMs + Random.nextLong(0L, 1_500L)
        }
        val exp = 2_000L shl (attempt - 1).coerceAtMost(5)
        val base = min(MAX_BACKOFF_MS, maxOf(serverRetryMs, exp))
        val jitter = Random.nextLong(0L, 2_000L)
        return min(MAX_BACKOFF_MS, base + jitter)
    }

    private fun sleepInterruptible(delayMs: Long) {
        if (delayMs <= 0L) return
        sleepLock.lock()
        try {
            if (!running.get() || reconnectRequested.get()) return
            wakeCondition.await(delayMs, TimeUnit.MILLISECONDS)
        } catch (_: InterruptedException) {
            // Despertado para cerrar o reconectar
        } finally {
            sleepLock.unlock()
        }
    }

    private fun signalWake() {
        sleepLock.lock()
        try {
            wakeCondition.signalAll()
        } finally {
            sleepLock.unlock()
        }
    }

    companion object {
        private const val TAG = "WatcherDoorbell"
        private const val DEFAULT_RETRY_MS = 4_000L
        private const val MAX_BACKOFF_MS = 60_000L
        private const val MAX_BACKOFF_ATTEMPT = 5
        private const val STABLE_CONNECTION_MS = 10_000L
        private const val AUTH_BACKOFF_MS = 5 * 60_000L
        private const val UNENROLLED_WAIT_MS = 15_000L
    }
}