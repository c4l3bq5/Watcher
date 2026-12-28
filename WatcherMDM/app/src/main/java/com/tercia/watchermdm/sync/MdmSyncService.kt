package com.tercia.watchermdm.sync

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.util.Log
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

class MdmSyncService : Service() {

    private val executor = Executors.newSingleThreadScheduledExecutor()
    private var scheduled: ScheduledFuture<*>? = null
    private lateinit var engine: MdmSyncEngine
    private lateinit var state: LocalStateStore

    override fun onCreate() {
        super.onCreate()
        engine = MdmSyncEngine(applicationContext)
        state = LocalStateStore(applicationContext)
        ensureChannel()
        val notif = buildNotification("Sincronización corporativa activa")
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIF_ID, notif)
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (!MdmVault(applicationContext).isEnrolled) {
            Log.w(TAG, "Servicio detenido: dispositivo no enrolado")
            stopSelf()
            return START_NOT_STICKY
        }

        val immediate = intent?.action == ACTION_SYNC_NOW
        scheduleNext(if (immediate) 0L else 2L)
        return START_STICKY
    }

    private fun scheduleNext(delaySec: Long) {
        scheduled?.cancel(false)
        scheduled = executor.schedule({
            val nextInterval = engine.runCheckin().getOrElse { state.checkinIntervalSec }
            scheduleNext(nextInterval.toLong())
        }, delaySec, TimeUnit.SECONDS)
    }

    override fun onDestroy() {
        scheduled?.cancel(true)
        executor.shutdownNow()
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