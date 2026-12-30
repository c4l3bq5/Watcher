package com.tercia.watchermdm.sync

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.IBinder
import android.os.SystemClock
import android.util.Log
import com.tercia.watchermdm.net.MdmApiClient
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

class MdmSyncService : Service() {

    private val syncExecutor = Executors.newSingleThreadScheduledExecutor()
    private val schedulerLock = Any()
    private val isDestroyed = AtomicBoolean(false)
    private val checkinInFlight = AtomicBoolean(false)
    private val pendingAfterInFlight = AtomicBoolean(false)

    private var regularCheckinFuture: ScheduledFuture<*>? = null
    private var debouncedSyncFuture: ScheduledFuture<*>? = null
    private var hasCompletedCheckin = false
    private var lastCheckinCompletedElapsedMs = 0L

    private lateinit var vault: MdmVault
    private lateinit var state: LocalStateStore
    private lateinit var api: MdmApiClient
    private lateinit var engine: MdmSyncEngine
    private lateinit var doorbellClient: DoorbellStreamClient

    private var connectivityManager: ConnectivityManager? = null
    private var networkCallbackRegistered = false
    private var lastNetworkHandle: Long? = null
    private var networkLostSeen = false

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            val handle = network.networkHandle
            val prev = lastNetworkHandle
            val wasLost = networkLostSeen
            lastNetworkHandle = handle
            networkLostSeen = false

            if (wasLost || (prev != null && prev != handle)) {
                Log.i(TAG, "Cambio/recuperación de red ($prev -> $handle); reconectando SSE")
                doorbellClient.forceReconnect(if (wasLost) "network_restored" else "network_changed")
            }
        }

        override fun onLost(network: Network) {
            if (lastNetworkHandle == network.networkHandle) {
                lastNetworkHandle = null
                networkLostSeen = true
                Log.i(TAG, "Red perdida; SSE aguardará nueva conexión")
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        vault = MdmVault(applicationContext)
        state = LocalStateStore(applicationContext)
        api = MdmApiClient()
        engine = MdmSyncEngine(applicationContext, api)
        doorbellClient = DoorbellStreamClient(
            vault = vault,
            api = api,
            onWake = { reason -> requestSync("doorbell:$reason", bypassRateLimit = false) },
            onConnected = { requestSync("sse_connected", bypassRateLimit = false) },
            context = applicationContext,
            state = state
        )

        ensureChannel()
        val notif = buildNotification("Sincronización corporativa activa")
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIF_ID, notif)
        }

        registerNetworkCallback()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (!vault.isEnrolled) {
            Log.w(TAG, "Servicio detenido: dispositivo no enrolado")
            stopSelf()
            return START_NOT_STICKY
        }

        doorbellClient.startIfNeeded()

        val immediate = intent?.action == ACTION_SYNC_NOW
        requestSync(
            reason = if (immediate) "manual_sync_now" else "service_start",
            bypassRateLimit = immediate
        )
        return START_STICKY
    }

    private fun requestSync(reason: String, bypassRateLimit: Boolean) {
        if (isDestroyed.get()) return
        synchronized(schedulerLock) {
            if (checkinInFlight.get()) {
                pendingAfterInFlight.set(true)
                Log.d(TAG, "Check-in en curso; se agenda uno al terminar ($reason)")
                return
            }

            val delayMs = if (bypassRateLimit || !hasCompletedCheckin) {
                0L
            } else {
                val elapsedSinceLast = SystemClock.elapsedRealtime() - lastCheckinCompletedElapsedMs
                (MIN_SYNC_GAP_MS - elapsedSinceLast).coerceAtLeast(0L)
            }

            if (debouncedSyncFuture?.let { !it.isDone } == true) {
                if (!bypassRateLimit) {
                    Log.d(TAG, "Timbre fusionado en cola existente ($reason)")
                    return
                }
                debouncedSyncFuture?.cancel(false)
            }

            Log.i(TAG, "Agendando check-in en ${delayMs}ms ($reason)")
            debouncedSyncFuture = syncExecutor.schedule(
                { executeCheckin(reason) },
                delayMs,
                TimeUnit.MILLISECONDS
            )
        }
    }

    private fun executeCheckin(reason: String) {
        if (isDestroyed.get()) return
        synchronized(schedulerLock) {
            debouncedSyncFuture = null
            checkinInFlight.set(true)
        }

        val nextIntervalSec = try {
            engine.runCheckin().getOrElse { state.checkinIntervalSec }
        } finally {
            val runFollowUp = synchronized(schedulerLock) {
                checkinInFlight.set(false)
                hasCompletedCheckin = true
                lastCheckinCompletedElapsedMs = SystemClock.elapsedRealtime()
                pendingAfterInFlight.getAndSet(false)
            }
            if (runFollowUp && !isDestroyed.get()) {
                requestSync("pending_after:$reason", bypassRateLimit = false)
            }
        }

        schedulePeriodicPoll(nextIntervalSec.toLong())
    }

    private fun schedulePeriodicPoll(delaySec: Long) {
        if (isDestroyed.get()) return
        synchronized(schedulerLock) {
            regularCheckinFuture?.cancel(false)
            regularCheckinFuture = syncExecutor.schedule(
                { executeCheckin("periodic_poll") },
                delaySec.coerceAtLeast(30L),
                TimeUnit.SECONDS
            )
        }
    }

    private fun registerNetworkCallback() {
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
        connectivityManager = cm
        try {
            lastNetworkHandle = cm.activeNetwork?.networkHandle
            cm.registerDefaultNetworkCallback(networkCallback)
            networkCallbackRegistered = true
        } catch (e: SecurityException) {
            Log.w(TAG, "Sin permiso ACCESS_NETWORK_STATE para NetworkCallback: ${e.message}")
        } catch (e: Exception) {
            Log.w(TAG, "No se pudo registrar NetworkCallback: ${e.message}")
        }
    }

    private fun unregisterNetworkCallback() {
        if (!networkCallbackRegistered) return
        try {
            connectivityManager?.unregisterNetworkCallback(networkCallback)
        } catch (_: Exception) {
            // Ya desregistrado
        } finally {
            networkCallbackRegistered = false
        }
    }

    override fun onDestroy() {
        isDestroyed.set(true)
        unregisterNetworkCallback()
        doorbellClient.stop()
        synchronized(schedulerLock) {
            regularCheckinFuture?.cancel(true)
            debouncedSyncFuture?.cancel(true)
        }
        syncExecutor.shutdownNow()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java)
            val ch = NotificationChannel(
                CHANNEL_ID,
                "Watcher MDM",
                NotificationManager.IMPORTANCE_LOW
            ).apply {
                description = "Mantiene la conexión con la consola MDM corporativa"
                setShowBadge(false)
            }
            nm.createNotificationChannel(ch)
        }
    }

    private fun buildNotification(text: String): Notification {
        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notification.Builder(this, CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }
        return builder
            .setContentTitle("Watcher MDM")
            .setContentText(text)
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val TAG = "WatcherSyncService"
        private const val CHANNEL_ID = "watcher_mdm_sync"
        private const val NOTIF_ID = 1001
        private const val MIN_SYNC_GAP_MS = 3_000L
        const val ACTION_SYNC_NOW = "com.tercia.watchermdm.action.SYNC_NOW"

        fun start(context: Context, syncNow: Boolean = false) {
            val intent = Intent(context, MdmSyncService::class.java).apply {
                if (syncNow) action = ACTION_SYNC_NOW
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }
    }
}