package com.tercia.watchermdm.location

import android.Manifest
import android.annotation.SuppressLint
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.BatteryManager
import android.os.Build
import android.os.HandlerThread
import android.util.Log
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference

sealed class LocationResult {
    data class Success(
        val lat: Double,
        val lon: Double,
        val accuracy: Double,
        val provider: String,
        val battery: Int?,
        val recordedAt: String,
        val isFresh: Boolean
    ) : LocationResult()

    data class Failure(val reason: String) : LocationResult()
}

class LocationCollector(
    private val context: Context,
    private val dpm: DevicePolicyManager,
    private val admin: ComponentName
) {
    @SuppressLint("MissingPermission")
    fun collect(timeoutSeconds: Long = 12L): LocationResult {
        if (!dpm.isDeviceOwnerApp(context.packageName)) {
            return LocationResult.Failure("device_owner_required")
        }

        val perms = mutableListOf(
            Manifest.permission.ACCESS_COARSE_LOCATION,
            Manifest.permission.ACCESS_FINE_LOCATION
        )
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            perms.add(Manifest.permission.ACCESS_BACKGROUND_LOCATION)
        }
        for (perm in perms) {
            val granted = dpm.setPermissionGrantState(
                admin,
                context.packageName,
                perm,
                DevicePolicyManager.PERMISSION_GRANT_STATE_GRANTED
            )
            if (!granted) {
                return LocationResult.Failure("permission_grant_failed:$perm")
            }
        }

        val lm = context.getSystemService(Context.LOCATION_SERVICE) as LocationManager
        val locationEnabled = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            lm.isLocationEnabled
        } else {
            lm.isProviderEnabled(LocationManager.GPS_PROVIDER) ||
                    lm.isProviderEnabled(LocationManager.NETWORK_PROVIDER)
        }
        if (!locationEnabled) {
            return LocationResult.Failure("location_disabled")
        }

        val fresh = requestFreshFix(lm, timeoutSeconds)
        if (fresh != null) {
            return toSuccess(fresh, isFresh = true)
        }

        val lastKnown = bestLastKnown(lm)
        if (lastKnown != null) {
            return toSuccess(lastKnown, isFresh = false)
        }

        return LocationResult.Failure("location_unavailable")
    }

    @SuppressLint("MissingPermission")
    private fun requestFreshFix(lm: LocationManager, timeoutSeconds: Long): Location? {
        val providers = listOf(
            LocationManager.GPS_PROVIDER,
            LocationManager.NETWORK_PROVIDER
        ).filter { runCatching { lm.isProviderEnabled(it) }.getOrDefault(false) }

        if (providers.isEmpty()) return null

        val thread = HandlerThread("WatcherLocateThread").apply { start() }
        val latch = CountDownLatch(1)
        val resultRef = AtomicReference<Location?>(null)

        val listener = object : LocationListener {
            override fun onLocationChanged(location: Location) {
                if (resultRef.compareAndSet(null, location)) {
                    latch.countDown()
                }
            }
        }

        return try {
            for (provider in providers) {
                runCatching {
                    lm.requestLocationUpdates(provider, 0L, 0f, listener, thread.looper)
                }.onFailure {
                    Log.w(TAG, "No se pudo suscribir a $provider: ${it.message}")
                }
            }
            latch.await(timeoutSeconds, TimeUnit.SECONDS)
            resultRef.get()
        } finally {
            runCatching { lm.removeUpdates(listener) }
            thread.quitSafely()
        }
    }

    @SuppressLint("MissingPermission")
    private fun bestLastKnown(lm: LocationManager): Location? {
        val candidates = listOf(
            LocationManager.GPS_PROVIDER,
            LocationManager.NETWORK_PROVIDER,
            LocationManager.PASSIVE_PROVIDER
        ).mapNotNull { provider ->
            runCatching { lm.getLastKnownLocation(provider) }.getOrNull()
        }
        return candidates.maxByOrNull { it.time }
    }

    private fun toSuccess(loc: Location, isFresh: Boolean): LocationResult.Success {
        val bm = context.getSystemService(Context.BATTERY_SERVICE) as? BatteryManager
        val battery = bm?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
            ?.takeIf { it in 0..100 }

        val isoFormat = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US).apply {
            timeZone = TimeZone.getTimeZone("UTC")
        }
        val recordedAt = isoFormat.format(Date(if (loc.time > 0) loc.time else System.currentTimeMillis()))

        return LocationResult.Success(
            lat = loc.latitude,
            lon = loc.longitude,
            accuracy = loc.accuracy.toDouble(),
            provider = loc.provider ?: "unknown",
            battery = battery,
            recordedAt = recordedAt,
            isFresh = isFresh
        )
    }

    companion object {
        private const val TAG = "WatcherLocation"
    }
}