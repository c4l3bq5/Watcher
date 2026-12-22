package com.tercia.watchermdm.data

import android.app.ActivityManager
import android.content.Context
import android.os.Build
import androidx.core.content.pm.PackageInfoCompat
import org.json.JSONArray
import org.json.JSONObject

object DeviceProfile {

    fun collect(context: Context): JSONObject {
        val pm = context.packageManager
        val apps = JSONArray()
        pm.getInstalledPackages(0).forEach { info ->
            apps.put(JSONObject().apply {
                put("pkg", info.packageName)
                put("versionCode", PackageInfoCompat.getLongVersionCode(info))
                put("versionName", info.versionName ?: "")
            })
        }

        val features = pm.systemAvailableFeatures
            .mapNotNull { it.name?.takeIf(String::isNotBlank) }
            .distinct()
            .sorted()

        val sharedLibraries = pm.systemSharedLibraryNames
            ?.filter { it.isNotBlank() }
            ?.distinct()
            ?.sorted()
            ?: emptyList()

        val glVersion = context.getSystemService(ActivityManager::class.java)
            ?.deviceConfigurationInfo
            ?.reqGlEsVersion
            ?: 0

        val metrics = context.resources.displayMetrics
        val radio = Build.getRadioVersion()?.takeIf { it.isNotBlank() } ?: "unknown"

        return JSONObject().apply {
            put("manufacturer", Build.MANUFACTURER)
            put("model", Build.MODEL)
            put("sdk", Build.VERSION.SDK_INT)
            put("androidRelease", Build.VERSION.RELEASE)
            put("abis", JSONArray(Build.SUPPORTED_ABIS.toList()))
            put("density", metrics.densityDpi)
            put("widthPx", metrics.widthPixels)
            put("heightPx", metrics.heightPixels)
            put("fingerprint", Build.FINGERPRINT)
            put("device", Build.DEVICE)
            put("product", Build.PRODUCT)
            put("brand", Build.BRAND)
            put("hardware", Build.HARDWARE)
            put("buildId", Build.ID)
            put("type", Build.TYPE)
            put("tags", Build.TAGS)
            put("bootloader", Build.BOOTLOADER)
            put("radio", radio)
            put("features", JSONArray(features))
            put("sharedLibraries", JSONArray(sharedLibraries))
            put("glVersion", glVersion)
            put("apps", apps)
        }
    }
}