package com.tercia.watchermdm.diag

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageInfo
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.PowerManager
import android.os.UserManager
import androidx.core.content.pm.PackageInfoCompat
import com.tercia.watchermdm.store.LocalStateStore
import org.json.JSONArray
import org.json.JSONObject
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

object DiagnosticsCollector {

    private const val MAX_PAYLOAD_BYTES = 240 * 1024

    fun collect(
        context: Context,
        state: LocalStateStore,
        dpm: DevicePolicyManager,
        admin: ComponentName
    ): JSONObject {
        val isOwner = runCatching { dpm.isDeviceOwnerApp(context.packageName) }.getOrDefault(false)
        val pkgInfo = readPackageInfo(context)
        val versionName = pkgInfo?.versionName ?: "0.1.0"
        val versionCode = pkgInfo?.let { PackageInfoCompat.getLongVersionCode(it) } ?: 0L

        val root = JSONObject()
            .put("collectedAt", nowUtcIso())
            .put("watcherVersion", versionName)
            .put("watcherVersionCode", versionCode)
            .put("sdk", Build.VERSION.SDK_INT)
            .put("androidRelease", Build.VERSION.RELEASE.orEmpty())
            .put("manufacturer", Build.MANUFACTURER.orEmpty())
            .put("model", Build.MODEL.orEmpty())
            .put("isDeviceOwner", isOwner)
            .put("activeUserRestrictions", readActiveRestrictions(context, dpm, admin, isOwner))
            .put("appliedPolicyHash", state.appliedPolicyHash)
            .put("desiredPolicyHash", state.desiredPolicyHash)
            .put("clockOffsetSec", state.lastClockOffsetSec)
            .put("deviceTimeIso", nowUtcIso())
            .put("networkType", readNetworkType(context))
            .put("batteryOptimizationExempt", isBatteryOptimizationExempt(context))
            .put("recentSyncEvents", runCatching { JSONArray(state.recentSyncEventsJson) }.getOrElse { JSONArray() })
            .put("recentSseEvents", runCatching { JSONArray(state.recentSseEventsJson) }.getOrElse { JSONArray() })
            .put("policyOutcomes", runCatching { JSONArray(state.lastPolicyOutcomesJson) }.getOrElse { JSONArray() })

        var logLimit = 96 * 1024
        var logs = WatcherLogRing.readRecentLogs(context, logLimit)
        root.put("logs", logs)

        while (root.toString().toByteArray(Charsets.UTF_8).size > MAX_PAYLOAD_BYTES && logLimit > 4096) {
            logLimit /= 2
            logs = WatcherLogRing.readRecentLogs(context, logLimit)
            root.put("logs", logs)
        }
        if (root.toString().toByteArray(Charsets.UTF_8).size > MAX_PAYLOAD_BYTES) {
            root.put("logs", logs.takeLast(2048))
        }

        return root
    }

    private fun readActiveRestrictions(
        context: Context,
        dpm: DevicePolicyManager,
        admin: ComponentName,
        isOwner: Boolean
    ): JSONArray {
        val arr = JSONArray()
        val bundle = runCatching {
            if (isOwner && Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                dpm.getUserRestrictions(admin)
            } else {
                (context.getSystemService(Context.USER_SERVICE) as? UserManager)?.userRestrictions
            }
        }.getOrNull() ?: return arr

        bundle.keySet()
            .filter { runCatching { bundle.getBoolean(it, false) }.getOrDefault(false) }
            .sorted()
            .forEach { arr.put(it) }
        return arr
    }

    private fun readNetworkType(context: Context): String {
        val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            ?: return "unknown"
        val net = cm.activeNetwork ?: return "none"
        val caps = cm.getNetworkCapabilities(net) ?: return "unknown"
        return when {
            caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> "vpn"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
            else -> "other"
        }
    }

    private fun isBatteryOptimizationExempt(context: Context): Boolean {
        val pm = context.getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return false
        return runCatching { pm.isIgnoringBatteryOptimizations(context.packageName) }.getOrDefault(false)
    }

    @Suppress("DEPRECATION")
    private fun readPackageInfo(context: Context): PackageInfo? {
        return runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0)
        }.getOrNull()
    }

    private fun nowUtcIso(): String {
        val sdf = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US)
        sdf.timeZone = TimeZone.getTimeZone("UTC")
        return sdf.format(Date())
    }
}
