package com.tercia.watchermdm.apps

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.os.Build
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.net.DeviceAppDto
import com.tercia.watchermdm.store.LocalStateStore
import org.json.JSONArray
import org.json.JSONObject
import java.security.MessageDigest

data class AppInventorySnapshot(
    val hash: String,
    val apps: List<DeviceAppDto>
)

object AppInventory {

    @Suppress("DEPRECATION")
    fun collect(context: Context): AppInventorySnapshot {
        val pm = context.packageManager
        val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as? DevicePolicyManager
        val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)
        val isOwner = dpm != null && runCatching { dpm.isDeviceOwnerApp(context.packageName) }.getOrDefault(false)
        val state = LocalStateStore(context)

        val queryFlags = (
            PackageManager.MATCH_DISABLED_COMPONENTS or
                PackageManager.MATCH_DISABLED_UNTIL_USED_COMPONENTS or
                PackageManager.MATCH_UNINSTALLED_PACKAGES
            ).toLong()
        val launcherIntent = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
        val launcherActivities = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.queryIntentActivities(launcherIntent, PackageManager.ResolveInfoFlags.of(queryFlags))
        } else {
            pm.queryIntentActivities(launcherIntent, queryFlags.toInt())
        }

        val launchablePackages = LinkedHashSet<String>()
        val launcherLabels = HashMap<String, String>()
        for (info in launcherActivities) {
            val pkg = info.activityInfo?.packageName?.trim().orEmpty()
            if (pkg.isEmpty()) continue
            launchablePackages.add(pkg)
            if (!launcherLabels.containsKey(pkg)) {
                val lbl = runCatching { info.loadLabel(pm).toString().trim() }.getOrNull()
                if (!lbl.isNullOrEmpty()) {
                    launcherLabels[pkg] = lbl
                }
            }
        }

        val policyManagedPackages = collectPolicyManagedPackages(state)

        // Consulta todos los paquetes incluyendo deshabilitados/ocultos para no perder apps bloqueadas por el MDM.
        val installedFlags = PackageManager.MATCH_UNINSTALLED_PACKAGES.toLong()
        val installedPackages = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(installedFlags))
        } else {
            pm.getInstalledPackages(installedFlags.toInt())
        }

        val apps = ArrayList<DeviceAppDto>()
        val seen = HashSet<String>()

        for (info in installedPackages) {
            val pkg = info.packageName
            if (!seen.add(pkg)) continue

            val isLaunchable = pkg in launchablePackages
            val isHidden = if (isOwner) {
                runCatching { dpm.isApplicationHidden(admin, pkg) }.getOrDefault(false)
            } else {
                false
            }
            val isPolicyManaged = pkg in policyManagedPackages
            val isSelf = pkg == context.packageName

            // Solo reporta apps reales visibles en el launcher, ocultas/bloqueadas por política, o WatcherMDM.
            if (!isLaunchable && !isHidden && !isPolicyManaged && !isSelf) {
                continue
            }

            val vCode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                info.longVersionCode
            } else {
                info.versionCode.toLong()
            }
            val appInfo = info.applicationInfo
            val label = launcherLabels[pkg]
                ?: appInfo?.let {
                    runCatching { pm.getApplicationLabel(it).toString().trim() }.getOrNull()
                }?.takeIf { it.isNotEmpty() }
                ?: pkg.substringAfterLast('.')

            val isSystem = (appInfo != null && (
                (appInfo.flags and ApplicationInfo.FLAG_SYSTEM) != 0 ||
                    (appInfo.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0
                )) || pkg.startsWith("android.auto_generated_rro")

            apps.add(
                DeviceAppDto(
                    packageName = pkg,
                    versionCode = vCode,
                    versionName = info.versionName,
                    label = label,
                    isSystem = isSystem,
                    isLaunchable = isLaunchable,
                    isHidden = isHidden
                )
            )
        }

        val sorted = apps.sortedBy { it.packageName }
        val md = MessageDigest.getInstance("SHA-256")
        sorted.forEach { app ->
            md.update(
                "${app.packageName}:${app.versionCode}:${app.versionName.orEmpty()}:${app.label.orEmpty()}:${app.isSystem}:${app.isLaunchable}:${app.isHidden}\n"
                    .toByteArray(Charsets.UTF_8)
            )
        }
        val hash = md.digest().joinToString("") { "%02x".format(it) }
        return AppInventorySnapshot(hash = hash, apps = sorted)
    }

    private fun collectPolicyManagedPackages(state: LocalStateStore): Set<String> {
        val out = LinkedHashSet<String>()
        parseArray(state.managedHiddenPackagesJson, out)
        parseArray(state.managedSuspendedPackagesJson, out)
        runCatching {
            val policy = JSONObject(state.lastPolicyJson)
            parseJsonArray(policy.optJSONArray("hidden_packages"), out)
            parseJsonArray(policy.optJSONArray("blockedPackages"), out)
            parseJsonArray(policy.optJSONArray("suspended_packages"), out)
        }
        return out
    }

    private fun parseArray(raw: String, out: MutableSet<String>) {
        runCatching { parseJsonArray(JSONArray(raw), out) }
    }

    private fun parseJsonArray(arr: JSONArray?, out: MutableSet<String>) {
        if (arr == null) return
        for (i in 0 until arr.length()) {
            val pkg = arr.optString(i, "").trim()
            if (pkg.isNotEmpty()) out.add(pkg)
        }
    }
}
