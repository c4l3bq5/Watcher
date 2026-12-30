package com.tercia.watchermdm.launcher

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.drawable.Drawable
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.Build
import android.util.Log
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.links.CorporateLinksConfig
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.store.LocalStateStore
import org.json.JSONArray
import org.json.JSONObject
import java.util.Calendar
import java.util.Locale

class LauncherDataSource(
    private val context: Context,
    private val stateStore: LocalStateStore = LocalStateStore(context)
) {
    private val pm: PackageManager = context.packageManager
    private val dpm: DevicePolicyManager =
        context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)
    private val connectivityManager =
        context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager

    // Small bounded cache so repeated resumes/scrolls don't re-rasterize icons on SM-A015M
    private val iconCache = HashMap<String, ImageBitmap>()

    fun readAllowedPackages(): Set<String> {
        val raw = stateStore.launcherAllowedPackagesJson
        val out = LinkedHashSet<String>()
        runCatching {
            val arr = JSONArray(raw)
            for (i in 0 until arr.length()) {
                val pkg = arr.optString(i, "").trim()
                if (pkg.isNotEmpty()) out.add(pkg)
            }
        }
        return out
    }

    fun readLauncherTexts(): LauncherTexts {
        val raw = stateStore.lastPolicyJson
        return runCatching {
            val policy = JSONObject(raw)
            val texts = policy.optJSONObject("launcher")?.optJSONObject("texts") ?: JSONObject()
            LauncherTexts(
                brandBadge = texts.optString("brandBadge", "").trim().ifEmpty { "MDM" },
                syncStatusLabel = texts.optString("syncStatusLabel", "").trim(),
                greetingMorning = texts.optString("greetingMorning", "").trim().ifEmpty { "Buenos días" },
                greetingAfternoon = texts.optString("greetingAfternoon", "").trim().ifEmpty { "Buenas tardes" },
                greetingEvening = texts.optString("greetingEvening", "").trim().ifEmpty { "Buenas noches" },
                greetingOverride = texts.optString("greetingOverride", "").trim(),
                tabAll = texts.optString("tabAll", "").trim().ifEmpty { "Todo" },
                tabApps = texts.optString("tabApps", "").trim().ifEmpty { "Apps" },
                tabLinks = texts.optString("tabLinks", "").trim().ifEmpty { "Enlaces" },
                linksSectionTitle = texts.optString("linksSectionTitle", "").trim(),
                appsSectionTitle = texts.optString("appsSectionTitle", "").trim().ifEmpty { "APLICACIONES" },
                supportTitle = texts.optString("supportTitle", "").trim().ifEmpty { "WatcherMDM · Soporte" }
            )
        }.getOrElse { LauncherTexts() }
    }

    fun readCorporateLinks(): CorporateLinksConfig {
        val raw = stateStore.corporateLinksJson
        return runCatching {
            val inner = JSONObject(raw)
            val wrapped = JSONObject().put("corporateLinks", inner)
            CorporateLinksManager.parseFromPolicy(wrapped)
        }.getOrElse {
            CorporateLinksConfig(CorporateLinksManager.DEFAULT_FOLDER_NAME, emptyList())
        }
    }

    @Suppress("DEPRECATION")
    fun loadLaunchableApps(allowedPackages: Set<String>): List<LauncherAppItem> {
        val isOwner = isDeviceOwner()
        val intent = Intent(Intent.ACTION_MAIN).apply {
            addCategory(Intent.CATEGORY_LAUNCHER)
        }
        val resolved = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.queryIntentActivities(intent, PackageManager.ResolveInfoFlags.of(0L))
        } else {
            pm.queryIntentActivities(intent, 0)
        }

        val activePackages = HashSet<String>()
        val itemsByPackage = LinkedHashMap<String, LauncherAppItem>()

        for (info in resolved) {
            val activityInfo = info.activityInfo ?: continue
            val pkg = activityInfo.packageName ?: continue

            // WatcherMDM itself is accessed through the discrete support/info control
            if (pkg == context.packageName) continue

            // Optional allowlist from policy
            if (allowedPackages.isNotEmpty() && pkg !in allowedPackages) continue

            // Skip already processed package duplicates (apps exposing multiple launcher activities)
            if (itemsByPackage.containsKey(pkg)) continue

            // Filter disabled or hidden apps
            val appInfo: ApplicationInfo = activityInfo.applicationInfo ?: continue
            if (!appInfo.enabled) continue
            if (isOwner && isHiddenByPolicy(pkg)) continue

            // Ensure there is actually a valid launch intent
            if (pm.getLaunchIntentForPackage(pkg) == null) continue

            val label = runCatching {
                info.loadLabel(pm).toString().trim()
            }.getOrDefault(pkg).ifEmpty { pkg }

            val icon = iconCache[pkg] ?: runCatching {
                val drawable = info.loadIcon(pm)
                drawableToBoundedBitmap(drawable, ICON_SIZE_PX)
            }.getOrNull()?.also { iconCache[pkg] = it }

            activePackages.add(pkg)
            itemsByPackage[pkg] = LauncherAppItem(
                packageName = pkg,
                label = label,
                icon = icon
            )
        }

        // Drop uninstalled icons from memory
        if (iconCache.size > activePackages.size + 12) {
            iconCache.keys.retainAll(activePackages)
        }

        return itemsByPackage.values.sortedBy { it.label.lowercase(Locale.getDefault()) }
    }

    fun readBatteryState(stickyIntent: Intent? = null): LauncherBatteryState {
        val intent = stickyIntent ?: runCatching {
            context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        }.getOrNull() ?: return LauncherBatteryState()

        val level = intent.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
        val scale = intent.getIntExtra(BatteryManager.EXTRA_SCALE, -1)
        val percent = if (level >= 0 && scale > 0) {
            ((level * 100f) / scale).toInt().coerceIn(0, 100)
        } else {
            0
        }
        val status = intent.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        val charging = status == BatteryManager.BATTERY_STATUS_CHARGING ||
            status == BatteryManager.BATTERY_STATUS_FULL
        return LauncherBatteryState(percent = percent, isCharging = charging)
    }

    fun readNetworkState(): LauncherNetworkState {
        val network = connectivityManager.activeNetwork
            ?: return LauncherNetworkState(NetworkKind.OFFLINE, "Sin red")
        val caps = connectivityManager.getNetworkCapabilities(network)
            ?: return LauncherNetworkState(NetworkKind.OFFLINE, "Sin red")

        val hasInternet = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        val isValidated = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
        val isWifi = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
        val isCell = caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)

        return when {
            !hasInternet || !isValidated && !isWifi && !isCell ->
                LauncherNetworkState(NetworkKind.NO_INTERNET, "Sin internet")
            isWifi && !isValidated ->
                LauncherNetworkState(NetworkKind.NO_INTERNET, "Wi-Fi · sin red")
            isWifi ->
                LauncherNetworkState(NetworkKind.WIFI, "Wi-Fi")
            isCell && !isValidated ->
                LauncherNetworkState(NetworkKind.NO_INTERNET, "Datos · sin red")
            isCell ->
                LauncherNetworkState(NetworkKind.CELLULAR, "Datos")
            else ->
                LauncherNetworkState(NetworkKind.WIFI, "Conectado")
        }
    }

    fun readClockSnapshot(): Triple<String, String, String> {
        val texts = readLauncherTexts()
        val cal = Calendar.getInstance()
        val hour = cal.get(Calendar.HOUR_OF_DAY)
        val minute = cal.get(Calendar.MINUTE)
        val day = cal.get(Calendar.DAY_OF_MONTH)
        val monthIdx = cal.get(Calendar.MONTH).coerceIn(0, MONTHS_ES.lastIndex)
        val year = cal.get(Calendar.YEAR)

        val timeText = String.format(Locale.US, "%02d:%02d", hour, minute)
        val greeting = if (texts.greetingOverride.isNotBlank()) {
            texts.greetingOverride
        } else {
            when {
                hour in 6..11 -> texts.greetingMorning
                hour in 12..19 -> texts.greetingAfternoon
                else -> texts.greetingEvening
            }
        }
        val dateText = String.format(Locale.US, "%02d - %s - %d", day, MONTHS_ES[monthIdx], year)
        return Triple(timeText, greeting, dateText)
    }

    fun readSystemState(
        batteryOverride: LauncherBatteryState? = null,
        networkOverride: LauncherNetworkState? = null
    ): LauncherSystemState {
        val (timeText, greeting, dateText) = readClockSnapshot()
        val allowed = readAllowedPackages()
        return LauncherSystemState(
            timeText = timeText,
            greetingText = greeting,
            dateText = dateText,
            battery = batteryOverride ?: readBatteryState(),
            network = networkOverride ?: readNetworkState(),
            isDeviceOwner = isDeviceOwner(),
            lastCheckinEpochMs = stateStore.lastCheckinEpochMs,
            customLauncherPolicyEnabled = stateStore.customLauncherEnabled,
            allowedPackagesCount = allowed.size,
            deviceModel = "${Build.MANUFACTURER} ${Build.MODEL}".trim(),
            deviceDisplayName = stateStore.deviceDisplayName,
            deviceGroupName = stateStore.deviceGroupName,
            assignedUser = stateStore.assignedUser
        )
    }

    fun isDeviceOwner(): Boolean = runCatching {
        dpm.isDeviceOwnerApp(context.packageName)
    }.getOrDefault(false)

    private fun isHiddenByPolicy(packageName: String): Boolean {
        return runCatching {
            dpm.isApplicationHidden(admin, packageName)
        }.getOrDefault(false)
    }

    private fun drawableToBoundedBitmap(drawable: Drawable, sizePx: Int): ImageBitmap {
        val bmp = Bitmap.createBitmap(sizePx, sizePx, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)
        drawable.setBounds(0, 0, sizePx, sizePx)
        drawable.draw(canvas)
        return bmp.asImageBitmap()
    }

    fun launchApp(packageName: String): Boolean {
        return runCatching {
            val launchIntent = pm.getLaunchIntentForPackage(packageName) ?: return false
            launchIntent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(launchIntent)
            true
        }.onFailure {
            Log.e(TAG, "No se pudo abrir app $packageName: ${it.message}")
        }.getOrDefault(false)
    }

    fun clearIconCache() {
        iconCache.clear()
    }

    companion object {
        private const val TAG = "WatcherLauncherData"
        private const val ICON_SIZE_PX = 96
        private val MONTHS_ES = arrayOf(
            "enero", "febrero", "marzo", "abril", "mayo", "junio",
            "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"
        )
    }
}
