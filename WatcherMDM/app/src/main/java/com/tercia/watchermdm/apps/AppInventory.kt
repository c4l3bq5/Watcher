package com.tercia.watchermdm.apps

import android.content.Context
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.os.Build
import com.tercia.watchermdm.net.DeviceAppDto
import java.security.MessageDigest

data class AppInventorySnapshot(
    val hash: String,
    val apps: List<DeviceAppDto>
)

object AppInventory {

    @Suppress("DEPRECATION")
    fun collect(context: Context): AppInventorySnapshot {
        val pm = context.packageManager
        val packages = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(0L))
        } else {
            pm.getInstalledPackages(0)
        }

        val apps = packages
            .map { info ->
                val vCode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    info.longVersionCode
                } else {
                    info.versionCode.toLong()
                }
                val appInfo = info.applicationInfo
                val label = appInfo?.let {
                    runCatching { pm.getApplicationLabel(it).toString().trim() }.getOrNull()
                }?.takeIf { it.isNotEmpty() } ?: info.packageName.substringAfterLast('.')
                val isSystem = (appInfo != null && (
                    (appInfo.flags and ApplicationInfo.FLAG_SYSTEM) != 0 ||
                        (appInfo.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0
                    )) || info.packageName.startsWith("android.auto_generated_rro")

                DeviceAppDto(
                    packageName = info.packageName,
                    versionCode = vCode,
                    versionName = info.versionName,
                    label = label,
                    isSystem = isSystem
                )
            }
            .sortedBy { it.packageName }

        val md = MessageDigest.getInstance("SHA-256")
        apps.forEach { app ->
            md.update("${app.packageName}:${app.versionCode}:${app.versionName.orEmpty()}:${app.label.orEmpty()}:${app.isSystem}\n".toByteArray(Charsets.UTF_8))
        }
        val hash = md.digest().joinToString("") { "%02x".format(it) }
        return AppInventorySnapshot(hash = hash, apps = apps)
    }
}