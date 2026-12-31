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
import com.tercia.watchermdm.diag.WatcherLogRing
import com.tercia.watchermdm.launcher.LauncherActivity
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.net.PolicyRuleOutcomeDto
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.roundToInt

data class PolicyApplyOutcome(
    val fullyApplied: Boolean,
    val checkinIntervalSec: Int,
    val outcomes: List<PolicyRuleOutcomeDto> = emptyList()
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
        val outcomes = mutableListOf<PolicyRuleOutcomeDto>()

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
            WatcherLogRing.log(context, TAG, "W", "Equipo sin Device Owner al aplicar política")
            val activeRules = listOf(
                "disable_camera" to disableCamera,
                "hide_play_store" to hidePlayStore,
                "disallow_apps_control" to blockAppsControl,
                "custom_launcher_enabled" to customLauncherEnabled,
                "organization_name" to orgName.isNotEmpty(),
                "lock_screen_info" to lockScreenInfo.isNotEmpty(),
                "hidden_packages" to hiddenPackages.isNotEmpty(),
                "suspended_packages" to suspendedPackages.isNotEmpty(),
                "disallow_install_unknown_sources" to disallowUnknownSources,
                "disallow_uninstall_apps" to disallowUninstallApps,
                "disallow_safe_boot" to disallowSafeBoot,
                "disallow_factory_reset" to disallowFactoryReset,
                "disallow_usb_file_transfer" to disallowUsbTransfer,
                "lock_volume" to lockVolume,
                "disallow_set_wallpaper" to disallowSetWallpaper
            )
            var anyFailed = false
            for ((key, required) in activeRules) {
                if (required) {
                    anyFailed = true
                    outcomes.add(
                        PolicyRuleOutcomeDto(
                            ruleKey = key,
                            status = "failed",
                            errorClass = "NotDeviceOwner",
                            errorMessage = "El equipo no tiene permisos de Device Owner"
                        )
                    )
                } else {
                    outcomes.add(PolicyRuleOutcomeDto(ruleKey = key, status = "skipped"))
                }
            }
            return PolicyApplyOutcome(
                fullyApplied = !anyFailed,
                checkinIntervalSec = interval,
                outcomes = outcomes
            )
        }

        var allOk = true

        allOk = applyRule(outcomes, "agent_uninstall_protection") {
            dpm.setUninstallBlocked(admin, context.packageName, true)
            "ok"
        } && allOk

        allOk = applyRule(outcomes, "auto_time") {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                dpm.setAutoTimeEnabled(admin, true)
            } else {
                dpm.setAutoTimeRequired(admin, true)
            }
            "ok"
        } && allOk

        allOk = applyRule(outcomes, "branding") {
            if (orgName.isEmpty() && lockScreenInfo.isEmpty() && shortSupportMsg.isEmpty() && longSupportMsg.isEmpty()) {
                applyBranding(orgName, lockScreenInfo, shortSupportMsg, longSupportMsg)
                "skipped"
            } else {
                applyBranding(orgName, lockScreenInfo, shortSupportMsg, longSupportMsg)
                "ok"
            }
        } && allOk

        allOk = applyRule(outcomes, "disable_camera") {
            dpm.setCameraDisabled(admin, disableCamera)
            if (disableCamera) "ok" else "skipped"
        } && allOk

        allOk = applyRule(outcomes, "disable_screen_capture") {
            dpm.setScreenCaptureDisabled(admin, disableScreenCapture)
            if (disableScreenCapture) "ok" else "skipped"
        } && allOk

        allOk = applyRule(outcomes, "hidden_packages") {
            reconcileHiddenPackages(hiddenPackages, hidePlayStore)
            if (hiddenPackages.isNotEmpty() || hidePlayStore) "ok" else "skipped"
        } && allOk

        allOk = applyRule(outcomes, "suspended_packages") {
            reconcileSuspendedPackages(suspendedPackages)
            if (suspendedPackages.isNotEmpty()) "ok" else "skipped"
        } && allOk

        allOk = applyRule(outcomes, "uninstall_blocked_packages") {
            reconcileUninstallBlocked(uninstallBlockedPackages)
            if (uninstallBlockedPackages.isNotEmpty()) "ok" else "skipped"
        } && allOk

        allOk = applyRestrictionRule(outcomes, "disallow_apps_control", UserManager.DISALLOW_APPS_CONTROL, blockAppsControl) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_uninstall_apps", UserManager.DISALLOW_UNINSTALL_APPS, disallowUninstallApps) && allOk
        allOk = applyRule(outcomes, "disallow_install_unknown_sources") {
            setRestriction(UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES, disallowUnknownSources)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                setRestriction(UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES_GLOBALLY, disallowUnknownSources)
            }
            if (disallowUnknownSources) "ok" else "skipped"
        } && allOk

        allOk = applyRestrictionRule(outcomes, "disallow_bluetooth", UserManager.DISALLOW_BLUETOOTH, disallowBluetooth) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_config_wifi", UserManager.DISALLOW_CONFIG_WIFI, disallowConfigWifi) && allOk
        allOk = applyRule(outcomes, "disable_status_bar") {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                dpm.setStatusBarDisabled(admin, disableStatusBar)
                if (disableStatusBar) "ok" else "skipped"
            } else {
                "skipped"
            }
        } && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_safe_boot", UserManager.DISALLOW_SAFE_BOOT, disallowSafeBoot) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_factory_reset", UserManager.DISALLOW_FACTORY_RESET, disallowFactoryReset) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_usb_file_transfer", UserManager.DISALLOW_USB_FILE_TRANSFER, disallowUsbTransfer) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_mount_physical_media", UserManager.DISALLOW_MOUNT_PHYSICAL_MEDIA, disallowPhysicalMedia) && allOk
        allOk = applyRestrictionRule(outcomes, "disallow_config_tethering", UserManager.DISALLOW_CONFIG_TETHERING, disallowTethering) && allOk

        allOk = applyRule(outcomes, "disallow_debugging_features") {
            setRestriction(UserManager.DISALLOW_DEBUGGING_FEATURES, disallowDebugging)
            if (disallowDebugging) {
                runCatching {
                    dpm.setGlobalSetting(admin, Settings.Global.DEVELOPMENT_SETTINGS_ENABLED, "0")
                }
                "ok"
            } else {
                "skipped"
            }
        } && allOk

        allOk = applyRestrictionRule(outcomes, "disallow_unmute_microphone", UserManager.DISALLOW_UNMUTE_MICROPHONE, disallowUnmuteMic) && allOk

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            allOk = applyRestrictionRule(outcomes, "disallow_airplane_mode", UserManager.DISALLOW_AIRPLANE_MODE, disallowAirplaneMode) && allOk
            allOk = applyRestrictionRule(outcomes, "disallow_config_date_time", UserManager.DISALLOW_CONFIG_DATE_TIME, disallowConfigDateTime) && allOk
            allOk = applyRestrictionRule(outcomes, "disallow_config_location", UserManager.DISALLOW_CONFIG_LOCATION, disallowConfigLocation) && allOk
        }

        allOk = applyRule(outcomes, "audio_policy") {
            applyAudioPolicy(muteMasterVolume, fixedRingPct, fixedMediaPct, lockVolume)
            if (muteMasterVolume || fixedRingPct != null || fixedMediaPct != null || lockVolume) "ok" else "skipped"
        } && allOk

        allOk = applyRule(outcomes, "wallpaper") {
            if (wallpaperUrl.isEmpty()) {
                "skipped"
            } else {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    dpm.clearUserRestriction(admin, UserManager.DISALLOW_SET_WALLPAPER)
                }
                val err = WallpaperPolicyManager.applyWithError(
                    context = context,
                    state = state,
                    serverBaseUrl = vault.serverUrl.orEmpty(),
                    rawUrl = wallpaperUrl,
                    expectedSha256 = wallpaperSha256,
                    target = wallpaperTarget
                )
                if (err != null) {
                    throw IllegalStateException(err)
                }
                "ok"
            }
        } && allOk

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            allOk = applyRestrictionRule(outcomes, "disallow_set_wallpaper", UserManager.DISALLOW_SET_WALLPAPER, disallowSetWallpaper) && allOk
        }

        // Marcadores corporativos de Chrome (no bloqueante si Chrome no está instalado)
        applyRule(outcomes, "chrome_bookmarks") {
            if (linksConfig.items.isEmpty()) {
                CorporateLinksManager.applyChromeBookmarks(context, dpm, admin, linksConfig)
                "skipped"
            } else {
                val applied = CorporateLinksManager.applyChromeBookmarks(context, dpm, admin, linksConfig)
                if (applied) "ok" else "skipped"
            }
        }

        allOk = applyRule(outcomes, "custom_launcher_enabled") {
            applyCustomLauncherPolicy(customLauncherEnabled)
            if (customLauncherEnabled) "ok" else "skipped"
        } && allOk

        return PolicyApplyOutcome(
            fullyApplied = allOk,
            checkinIntervalSec = interval,
            outcomes = outcomes
        )
    }

    /**
     * Libera todas las restricciones y políticas aplicadas por el MDM para permitir
     * una desvinculación limpia y evitar que el dispositivo quede bloqueado.
     */
    @Suppress("DEPRECATION")
    fun releaseAllRestrictions() {
        if (!isDeviceOwner()) {
            Log.w(TAG, "releaseAllRestrictions: equipo sin Device Owner, limpiando solo estado local")
            state.customLauncherEnabled = false
            state.managedHiddenPackagesJson = "[]"
            state.managedSuspendedPackagesJson = "[]"
            state.managedUninstallBlockedPackagesJson = "[]"
            return
        }

        val restrictions = mutableListOf(
            UserManager.DISALLOW_FACTORY_RESET,
            UserManager.DISALLOW_SAFE_BOOT,
            UserManager.DISALLOW_UNINSTALL_APPS,
            UserManager.DISALLOW_ADD_USER,
            UserManager.DISALLOW_MODIFY_ACCOUNTS,
            UserManager.DISALLOW_APPS_CONTROL,
            UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES,
            UserManager.DISALLOW_BLUETOOTH,
            UserManager.DISALLOW_CONFIG_WIFI,
            UserManager.DISALLOW_USB_FILE_TRANSFER,
            UserManager.DISALLOW_MOUNT_PHYSICAL_MEDIA,
            UserManager.DISALLOW_CONFIG_TETHERING,
            UserManager.DISALLOW_DEBUGGING_FEATURES,
            UserManager.DISALLOW_UNMUTE_MICROPHONE,
            UserManager.DISALLOW_ADJUST_VOLUME
        )
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            restrictions.add(UserManager.DISALLOW_AIRPLANE_MODE)
            restrictions.add(UserManager.DISALLOW_CONFIG_DATE_TIME)
            restrictions.add(UserManager.DISALLOW_CONFIG_LOCATION)
            restrictions.add(UserManager.DISALLOW_SET_WALLPAPER)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            restrictions.add(UserManager.DISALLOW_INSTALL_UNKNOWN_SOURCES_GLOBALLY)
        }

        for (key in restrictions) {
            runCatching { dpm.clearUserRestriction(admin, key) }
                .onFailure {
                    val msg = WatcherLogRing.sanitize(it.message)
                    Log.w(TAG, "No se pudo limpiar restricción $key: $msg")
                    WatcherLogRing.log(context, TAG, "W", "unenroll clearUserRestriction($key): $msg")
                }
        }

        runCatching { dpm.setCameraDisabled(admin, false) }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll setCameraDisabled: ${WatcherLogRing.sanitize(it.message)}") }
        runCatching { dpm.setScreenCaptureDisabled(admin, false) }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll setScreenCaptureDisabled: ${WatcherLogRing.sanitize(it.message)}") }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            runCatching { dpm.setStatusBarDisabled(admin, false) }
                .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll setStatusBarDisabled: ${WatcherLogRing.sanitize(it.message)}") }
        }
        runCatching { dpm.setMasterVolumeMuted(admin, false) }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll setMasterVolumeMuted: ${WatcherLogRing.sanitize(it.message)}") }
        runCatching { dpm.setLockTaskPackages(admin, emptyArray()) }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll setLockTaskPackages: ${WatcherLogRing.sanitize(it.message)}") }
        runCatching { dpm.clearPackagePersistentPreferredActivities(admin, context.packageName) }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll clearHome: ${WatcherLogRing.sanitize(it.message)}") }

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            runCatching { dpm.setFactoryResetProtectionPolicy(admin, null) }
                .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll clearFRP: ${WatcherLogRing.sanitize(it.message)}") }
        }

        // Mostrar nuevamente todas las apps ocultadas por política (+ Play Store)
        val toUnhide = LinkedHashSet<String>()
        toUnhide.addAll(parsePackageSet(runCatching { JSONArray(state.managedHiddenPackagesJson) }.getOrNull()))
        runCatching {
            val pol = JSONObject(state.lastPolicyJson)
            toUnhide.addAll(parsePackageSet(pol.optJSONArray("hidden_packages")))
            toUnhide.addAll(parsePackageSet(pol.optJSONArray("blockedPackages")))
        }
        toUnhide.add(PLAY_STORE_PACKAGE)
        for (pkg in toUnhide) {
            runCatching { dpm.setApplicationHidden(admin, pkg, false) }
                .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll unhide($pkg): ${WatcherLogRing.sanitize(it.message)}") }
        }

        // Des-suspender apps suspendidas por política
        val toUnsuspend = LinkedHashSet<String>()
        toUnsuspend.addAll(parsePackageSet(runCatching { JSONArray(state.managedSuspendedPackagesJson) }.getOrNull()))
        runCatching {
            val pol = JSONObject(state.lastPolicyJson)
            toUnsuspend.addAll(parsePackageSet(pol.optJSONArray("suspended_packages")))
        }
        if (toUnsuspend.isNotEmpty()) {
            runCatching { dpm.setPackagesSuspended(admin, toUnsuspend.toTypedArray(), false) }
                .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll unsuspend: ${WatcherLogRing.sanitize(it.message)}") }
        }

        // Quitar bloqueo de desinstalación (incluido WatcherMDM)
        val toUnblock = LinkedHashSet<String>()
        toUnblock.addAll(parsePackageSet(runCatching { JSONArray(state.managedUninstallBlockedPackagesJson) }.getOrNull()))
        toUnblock.add(context.packageName)
        for (pkg in toUnblock) {
            runCatching { dpm.setUninstallBlocked(admin, pkg, false) }
                .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll unblock($pkg): ${WatcherLogRing.sanitize(it.message)}") }
        }

        runCatching { applyBranding("", "", "", "") }
            .onFailure { WatcherLogRing.log(context, TAG, "W", "unenroll clearBranding: ${WatcherLogRing.sanitize(it.message)}") }

        state.customLauncherEnabled = false
        state.managedHiddenPackagesJson = "[]"
        state.managedSuspendedPackagesJson = "[]"
        state.managedUninstallBlockedPackagesJson = "[]"
        WatcherLogRing.log(context, TAG, "I", "Todas las restricciones MDM fueron liberadas para unenroll")
    }

    private inline fun applyRule(
        outcomes: MutableList<PolicyRuleOutcomeDto>,
        ruleKey: String,
        block: () -> String
    ): Boolean {
        return try {
            val status = block()
            outcomes.add(PolicyRuleOutcomeDto(ruleKey = ruleKey, status = status))
            true
        } catch (e: Throwable) {
            val cls = e::class.java.simpleName.ifBlank { "Exception" }
            val msg = WatcherLogRing.sanitize(e.message).ifBlank { cls }
            Log.e(TAG, "Error en regla '$ruleKey' ($cls): $msg", e)
            WatcherLogRing.log(context, TAG, "E", "rule=$ruleKey $cls: $msg")
            outcomes.add(
                PolicyRuleOutcomeDto(
                    ruleKey = ruleKey,
                    status = "failed",
                    errorClass = cls,
                    errorMessage = msg.take(200)
                )
            )
            false
        }
    }

    private fun applyRestrictionRule(
        outcomes: MutableList<PolicyRuleOutcomeDto>,
        ruleKey: String,
        restrictionKey: String,
        enabled: Boolean
    ): Boolean {
        return applyRule(outcomes, ruleKey) {
            setRestriction(restrictionKey, enabled)
            if (enabled) "ok" else "skipped"
        }
    }

    private fun applyBranding(
        orgName: String,
        lockScreenInfo: String,
        shortSupportMsg: String,
        longSupportMsg: String
    ) {
        dpm.setOrganizationName(admin, orgName.ifEmpty { null })
        dpm.setDeviceOwnerLockScreenInfo(admin, lockScreenInfo.ifEmpty { null })
        dpm.setShortSupportMessage(admin, shortSupportMsg.ifEmpty { null })
        dpm.setLongSupportMessage(admin, longSupportMsg.ifEmpty { null })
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
