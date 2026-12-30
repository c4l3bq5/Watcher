package com.tercia.watchermdm.admin

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.media.AudioManager
import android.os.Build
import android.os.UserManager
import android.provider.Settings
import android.util.Log
import com.tercia.watchermdm.launcher.LauncherActivity
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.store.LocalStateStore
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.roundToInt
import com.tercia.watchermdm.store.MdmVault

data class PolicyApplyOutcome(
    val fullyApplied: Boolean,
    val checkinIntervalSec: Int
)

class PolicyEngine(
    private val context: Context,
    private val state: LocalStateStore = LocalStateStore(context),
    private val vault: MdmVault = MdmVault(context)
) {

    private val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)

    fun isDeviceOwner(): Boolean = dpm.isDeviceOwnerApp(context.packageName)

    @Suppress("DEPRECATION")
    fun apply(policy: JSONObject): PolicyApplyOutcome {
        val interval = policy.optInt("checkin_interval_sec", 300).coerceIn(30, 3600)

        // Claves existentes (compatibilidad total)
        val disableCamera = policy.optBoolean("disable_camera", false)
        val hidePlayStore = policy.optBoolean("hide_play_store", false)
        val blockAppsControl = policy.optBoolean("disallow_apps_control", false)
        val customLauncherEnabled = policy.optBoolean("custom_launcher_enabled", false)
        val allowedPackagesJson = normalizePackagesJson(policy.optJSONArray("launcher_allowed_packages"))
        val linksConfig = CorporateLinksManager.parseFromPolicy(policy)
        state.corporateLinksJson = policy.optJSONObject("corporateLinks")?.toString() ?: "{}"
        state.customLauncherEnabled = customLauncherEnabled
        state.launcherAllowedPackagesJson = allowedPackagesJson

        // 1) Identidad corporativa y mensajes de soporte
        val orgName = policy.optString("organization_name", "").trim()
            .ifEmpty { policy.optString("organizationName", "").trim() }
        val lockScreenInfo = policy.optString("lock_screen_info", "").trim()
            .ifEmpty { policy.optString("lockScreenInfo", "").trim() }
        val shortSupportMsg = policy.optString("short_support_message", "").trim()
            .ifEmpty { policy.optString("shortSupportMessage", "").trim() }
        val longSupportMsg = policy.optString("long_support_message", "").trim()
            .ifEmpty { policy.optString("longSupportMessage", "").trim() }

        // 2) Restricciones de apps
        val hiddenPackages = parsePackageSet(policy.optJSONArray("hidden_packages")).apply {
            addAll(parsePackageSet(policy.optJSONArray("blockedPackages")))
        }
        val suspendedPackages = parsePackageSet(policy.optJSONArray("suspended_packages"))
        val uninstallBlockedPackages = parsePackageSet(policy.optJSONArray("uninstall_blocked_packages"))
        val disallowUnknownSources = policy.optBoolean("disallow_install_unknown_sources", false)
        val disallowUninstallApps = policy.optBoolean("disallow_uninstall_apps", false)

        // 3) Hardware, sistema y audio
        val disableScreenCapture = policy.optBoolean("disable_screen_capture", false)
        val disallowBluetooth = policy.optBoolean("disallow_bluetooth", false)
        val disallowConfigWifi = policy.optBoolean("disallow_config_wifi", false)
        val disableStatusBar = policy.optBoolean("disable_status_bar", false)
        val disallowSafeBoot = policy.optBoolean("disallow_safe_boot", false)
        val disallowFactoryReset = policy.optBoolean("disallow_factory_reset", false)
        val disallowUsbTransfer = policy.optBoolean("disallow_usb_file_transfer", false)
        val disallowPhysicalMedia = policy.optBoolean("disallow_mount_physical_media", false)
        val disallowAirplaneMode = policy.optBoolean("disallow_airplane_mode", false)
        val disallowTethering = policy.optBoolean("disallow_config_tethering", false)
        val disallowConfigDateTime = policy.optBoolean("disallow_config_date_time", false)
        val disallowConfigLocation = policy.optBoolean("disallow_config_location", false)
        val disallowDebugging = policy.optBoolean("disallow_debugging_features", false) ||
            (policy.optJSONObject("restrictions")?.optBoolean("disallowDebuggingFeatures", false) ?: false)
        val disallowUnmuteMic = policy.optBoolean("disallow_unmute_microphone", false)

        val lockVolume = policy.optBoolean("lock_volume", false)
        val muteMasterVolume = policy.optBoolean("mute_master_volume", false)
        val fixedRingPct = if (policy.has("fixed_ring_volume_pct") && !policy.isNull("fixed_ring_volume_pct")) {
            policy.optInt("fixed_ring_volume_pct", -1).takeIf { it in 0..100 }
        } else null
        val fixedMediaPct = if (policy.has("fixed_media_volume_pct") && !policy.isNull("fixed_media_volume_pct")) {
            policy.optInt("fixed_media_volume_pct", -1).takeIf { it in 0..100 }
        } else null

        // 4) Fondo de pantalla
        val wallpaperUrl = policy.optString("wallpaper_url", "").trim()
        val wallpaperSha256 = policy.optString("wallpaper_sha256", "").trim()
        val wallpaperTarget = policy.optString("wallpaper_target", "both").trim()
        val disallowSetWallpaper = policy.optBoolean("disallow_set_wallpaper", false)

        if (!isDeviceOwner()) {
            Log.w(TAG, "Equipo sin Device Owner: omitiendo restricciones DPM")
            val needsOwner = disableCamera || hidePlayStore || blockAppsControl || customLauncherEnabled ||
                    orgName.isNotEmpty() || lockScreenInfo.isNotEmpty() || hiddenPackages.isNotEmpty() ||
                    suspendedPackages.isNotEmpty() || disallowUnknownSources || disallowUninstallApps ||
                    disallowSafeBoot || disallowFactoryReset || disallowUsbTransfer || lockVolume ||
                    disallowSetWallpaper
            return PolicyApplyOutcome(fullyApplied = !needsOwner, checkinIntervalSec = interval)
        }

        return try {
            // Protección base del agente y reloj automático obligatorio
            dpm.setUninstallBlocked(admin, context.packageName, true)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                dpm.setAutoTimeEnabled(admin, true)
            } else {
                dpm.setAutoTimeRequired(admin, true)
            }

            // 1) Identidad corporativa (cambia "Este dispositivo pertenece a tu organización")
            applyBranding(orgName, lockScreenInfo, shortSupportMsg, longSupportMsg)

            // 2) Cámara, captura y apps (ocultas, suspendidas, protegidas)
            dpm.setCameraDisabled(admin, disableCamera)
            dpm.setScreenCaptureDisabled(admin, disableScreenCapture)
            reconcileHiddenPackages(hiddenPackages, hidePlayStore)
            reconcileSuspendedPackages(suspendedPackages)
            reconcileUninstallBlocked(uninstallBlockedPackages)

            setRestriction(UserManager.DISALLOW_APPS_CONTROL, blockAppsControl)
            setRestriction(UserManager.DISALLOW_UNINSTALL_APPS, disallowUninstallApps)
            setRestriction(UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES, disallowUnknownSources)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                setRestriction(UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES_GLOBALLY, disallowUnknownSources)
            }

            // 3) Hardware y sistema
            setRestriction(UserManager.DISALLOW_BLUETOOTH, disallowBluetooth)
            setRestriction(UserManager.DISALLOW_CONFIG_WIFI, disallowConfigWifi)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                runCatching { dpm.setStatusBarDisabled(admin, disableStatusBar) }
            }
            setRestriction(UserManager.DISALLOW_SAFE_BOOT, disallowSafeBoot)
            setRestriction(UserManager.DISALLOW_FACTORY_RESET, disallowFactoryReset)
            setRestriction(UserManager.DISALLOW_USB_FILE_TRANSFER, disallowUsbTransfer)
            setRestriction(UserManager.DISALLOW_MOUNT_PHYSICAL_MEDIA, disallowPhysicalMedia)
            setRestriction(UserManager.DISALLOW_CONFIG_TETHERING, disallowTethering)
            setRestriction(UserManager.DISALLOW_DEBUGGING_FEATURES, disallowDebugging)
            if (disallowDebugging) {
                runCatching {
                    dpm.setGlobalSetting(admin, Settings.Global.DEVELOPMENT_SETTINGS_ENABLED, "0")
                }
            }
            setRestriction(UserManager.DISALLOW_UNMUTE_MICROPHONE, disallowUnmuteMic)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                setRestriction(UserManager.DISALLOW_AIRPLANE_MODE, disallowAirplaneMode)
                setRestriction(UserManager.DISALLOW_CONFIG_DATE_TIME, disallowConfigDateTime)
                setRestriction(UserManager.DISALLOW_CONFIG_LOCATION, disallowConfigLocation)
            }

            // Audio y volumen (desbloquea antes de fijar niveles y luego aplica bloqueo)
            applyAudioPolicy(muteMasterVolume, fixedRingPct, fixedMediaPct, lockVolume)

            // 4) Fondo de pantalla (desbloquea antes de aplicar y luego bloquea cambios)
            var wallpaperOk = true
            if (wallpaperUrl.isNotEmpty()) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    dpm.clearUserRestriction(admin, UserManager.DISALLOW_SET_WALLPAPER)
                }
                wallpaperOk = WallpaperPolicyManager.applyIfNeeded(
                    context = context,
                    state = state,
                    serverBaseUrl = vault.serverUrl.orEmpty(),
                    rawUrl = wallpaperUrl,
                    expectedSha256 = wallpaperSha256,
                    target = wallpaperTarget
                )
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                setRestriction(UserManager.DISALLOW_SET_WALLPAPER, disallowSetWallpaper)
            }

            // Marcadores corporativos de Chrome y launcher HOME
            val chromeApplied = CorporateLinksManager.applyChromeBookmarks(
                context = context,
                dpm = dpm,
                admin = admin,
                config = linksConfig
            )
            if (!chromeApplied && linksConfig.items.isNotEmpty()) {
                Log.w(TAG, "No se pudieron aplicar ManagedBookmarks en Chrome; siguen disponibles en WatcherMDM")
            }

            applyCustomLauncherPolicy(customLauncherEnabled)

            PolicyApplyOutcome(fullyApplied = wallpaperOk, checkinIntervalSec = interval)
        } catch (e: Exception) {
            Log.e(TAG, "Error aplicando política DPM", e)
            PolicyApplyOutcome(fullyApplied = false, checkinIntervalSec = interval)
        }
    }

    private fun applyBranding(
        orgName: String,
        lockScreenInfo: String,
        shortSupportMsg: String,
        longSupportMsg: String
    ) {
        runCatching { dpm.setOrganizationName(admin, orgName.ifEmpty { null }) }
        runCatching { dpm.setDeviceOwnerLockScreenInfo(admin, lockScreenInfo.ifEmpty { null }) }
        runCatching { dpm.setShortSupportMessage(admin, shortSupportMsg.ifEmpty { null }) }
        runCatching { dpm.setLongSupportMessage(admin, longSupportMsg.ifEmpty { null }) }
    }

    private fun reconcileHiddenPackages(requested: Set<String>, hidePlayStore: Boolean) {
        val desired = LinkedHashSet<String>()
        for (pkg in requested) {
            if (!isCriticalPackage(pkg)) desired.add(pkg)
        }
        if (hidePlayStore) {
            desired.add(PLAY_STORE_PACKAGE)
        }

        val previous = parsePackageSet(runCatching { JSONArray(state.managedHiddenPackagesJson) }.getOrNull())
        // Re-habilitar paquetes que antes estaban ocultos y se retiraron de la política
        for (pkg in previous - desired) {
            runCatching { dpm.setApplicationHidden(admin, pkg, false) }
                .onFailure { Log.w(TAG, "No se pudo restaurar paquete $pkg: ${it.message}") }
        }
        if (!hidePlayStore && PLAY_STORE_PACKAGE !in desired) {
            runCatching { dpm.setApplicationHidden(admin, PLAY_STORE_PACKAGE, false) }
        }
        for (pkg in desired) {
            runCatching { dpm.setApplicationHidden(admin, pkg, true) }
                .onFailure { Log.w(TAG, "No se pudo ocultar paquete $pkg: ${it.message}") }
        }

        state.managedHiddenPackagesJson = toJsonArrayString(desired)
    }

    private fun reconcileSuspendedPackages(requested: Set<String>) {
        val desired = requested.filterNot { isCriticalPackage(it) }.toSet()
        val previous = parsePackageSet(runCatching { JSONArray(state.managedSuspendedPackagesJson) }.getOrNull())

        val toUnsuspend = (previous - desired).toTypedArray()
        if (toUnsuspend.isNotEmpty()) {
            runCatching { dpm.setPackagesSuspended(admin, toUnsuspend, false) }
                .onFailure { Log.w(TAG, "Error reactivando paquetes suspendidos: ${it.message}") }
        }

        val toSuspend = desired.toTypedArray()
        if (toSuspend.isNotEmpty()) {
            runCatching { dpm.setPackagesSuspended(admin, toSuspend, true) }
                .onFailure { Log.w(TAG, "Error suspendiendo paquetes: ${it.message}") }
        }

        state.managedSuspendedPackagesJson = toJsonArrayString(desired)
    }

    private fun reconcileUninstallBlocked(requested: Set<String>) {
        val desired = LinkedHashSet<String>(requested).apply { add(context.packageName) }
        val previous = parsePackageSet(runCatching { JSONArray(state.managedUninstallBlockedPackagesJson) }.getOrNull())

        for (pkg in previous - desired) {
            if (pkg == context.packageName) continue
            runCatching { dpm.setUninstallBlocked(admin, pkg, false) }
        }
        for (pkg in desired) {
            runCatching { dpm.setUninstallBlocked(admin, pkg, true) }
        }

        state.managedUninstallBlockedPackagesJson = toJsonArrayString(desired)
    }

    private fun applyAudioPolicy(
        muteMaster: Boolean,
        fixedRingPct: Int?,
        fixedMediaPct: Int?,
        lockVolume: Boolean
    ) {
        // Libera temporalmente el candado para poder ajustar niveles si cambió la política
        dpm.clearUserRestriction(admin, UserManager.DISALLOW_ADJUST_VOLUME)
        dpm.setMasterVolumeMuted(admin, muteMaster)

        if (!muteMaster && (fixedRingPct != null || fixedMediaPct != null)) {
            val audio = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
            fixedRingPct?.let { setStreamVolumePercent(audio, AudioManager.STREAM_RING, it) }
            fixedMediaPct?.let { setStreamVolumePercent(audio, AudioManager.STREAM_MUSIC, it) }
        }

        setRestriction(UserManager.DISALLOW_ADJUST_VOLUME, lockVolume)
    }

    private fun setStreamVolumePercent(audio: AudioManager, stream: Int, pct: Int) {
        try {
            val maxVol = audio.getStreamMaxVolume(stream)
            if (maxVol <= 0) return
            val target = ((maxVol * pct.coerceIn(0, 100)) / 100.0).roundToInt().coerceIn(0, maxVol)
            audio.setStreamVolume(stream, target, 0)
        } catch (e: SecurityException) {
            Log.w(TAG, "No se pudo ajustar stream $stream (posible modo No Molestar): ${e.message}")
        }
    }

    private fun setRestriction(key: String, enabled: Boolean) {
        if (enabled) {
            dpm.addUserRestriction(admin, key)
        } else {
            dpm.clearUserRestriction(admin, key)
        }
    }

    private fun isCriticalPackage(pkg: String): Boolean {
        return pkg == context.packageName || pkg in PROTECTED_SYSTEM_PACKAGES
    }

    private fun applyCustomLauncherPolicy(enabled: Boolean) {
        if (!isDeviceOwner()) return
        if (enabled) {
            val homeFilter = IntentFilter(Intent.ACTION_MAIN).apply {
                addCategory(Intent.CATEGORY_HOME)
                addCategory(Intent.CATEGORY_DEFAULT)
            }
            val launcherComponent = ComponentName(context, LauncherActivity::class.java)
            dpm.addPersistentPreferredActivity(admin, homeFilter, launcherComponent)
            Log.i(TAG, "Launcher corporativo establecido como HOME persistente")
        } else {
            dpm.clearPackagePersistentPreferredActivities(admin, context.packageName)
            Log.i(TAG, "Preferencia HOME liberada; control devuelto al launcher nativo")
        }
    }

    private fun parsePackageSet(raw: JSONArray?): LinkedHashSet<String> {
        val out = LinkedHashSet<String>()
        if (raw == null) return out
        for (i in 0 until raw.length()) {
            val pkg = raw.optString(i, "").trim()
            if (pkg.isNotEmpty()) out.add(pkg)
        }
        return out
    }

    private fun normalizePackagesJson(raw: JSONArray?): String = toJsonArrayString(parsePackageSet(raw))

    private fun toJsonArrayString(items: Collection<String>): String {
        val out = JSONArray()
        for (item in items) out.put(item)
        return out.toString()
    }

    companion object {
        private const val TAG = "WatcherPolicyEngine"
        private const val PLAY_STORE_PACKAGE = "com.android.vending"
        private val PROTECTED_SYSTEM_PACKAGES = setOf(
            "android",
            "com.android.systemui",
            "com.android.settings",
            "com.android.phone",
            "com.android.providers.telephony",
            "com.android.packageinstaller",
            "com.google.android.packageinstaller",
            "com.samsung.android.packageinstaller"
        )
    }
}