package com.tercia.watchermdm.admin

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.os.Build
import android.os.UserManager
import android.util.Log
import org.json.JSONObject
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.store.LocalStateStore

data class PolicyApplyOutcome(
    val fullyApplied: Boolean,
    val checkinIntervalSec: Int
)

class PolicyEngine(
    private val context: Context,
    private val state: LocalStateStore = LocalStateStore(context)
) {

    private val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)

    fun isDeviceOwner(): Boolean = dpm.isDeviceOwnerApp(context.packageName)

    @Suppress("DEPRECATION")
    fun apply(policy: JSONObject): PolicyApplyOutcome {
        val interval = policy.optInt("checkin_interval_sec", 300).coerceIn(30, 3600)
        val disableCamera = policy.optBoolean("disable_camera", false)
        val hidePlayStore = policy.optBoolean("hide_play_store", false)
        val blockAppsControl = policy.optBoolean("disallow_apps_control", false)
        val linksConfig = CorporateLinksManager.parseFromPolicy(policy)
        state.corporateLinksJson = policy.optJSONObject("corporateLinks")?.toString() ?: "{}"

        if (!isDeviceOwner()) {
            Log.w(TAG, "Equipo sin Device Owner: omitiendo restricciones DPM")
            val needsOwner = disableCamera || hidePlayStore || blockAppsControl
            return PolicyApplyOutcome(
                fullyApplied = !needsOwner,
                checkinIntervalSec = interval
            )
        }

        return try {
            // Protección base del agente y reloj automático obligatorio
            dpm.setUninstallBlocked(admin, context.packageName, true)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                dpm.setAutoTimeEnabled(admin, true)
            } else {
                dpm.setAutoTimeRequired(admin, true)
            }

            // Estado declarativo del grupo
            dpm.setCameraDisabled(admin, disableCamera)
            dpm.setApplicationHidden(admin, PLAY_STORE_PACKAGE, hidePlayStore)

            if (blockAppsControl) {
                dpm.addUserRestriction(admin, UserManager.DISALLOW_APPS_CONTROL)
            } else {
                dpm.clearUserRestriction(admin, UserManager.DISALLOW_APPS_CONTROL)
            }

            val chromeApplied = CorporateLinksManager.applyChromeBookmarks(
                context = context,
                dpm = dpm,
                admin = admin,
                config = linksConfig
            )
            if (!chromeApplied && linksConfig.items.isNotEmpty()) {
                Log.w(TAG, "No se pudieron aplicar ManagedBookmarks en Chrome; siguen disponibles en WatcherMDM")
            }

            PolicyApplyOutcome(fullyApplied = true, checkinIntervalSec = interval)
        } catch (e: Exception) {
            Log.e(TAG, "Error aplicando política DPM", e)
            PolicyApplyOutcome(fullyApplied = false, checkinIntervalSec = interval)
        }
    }

    companion object {
        private const val TAG = "WatcherPolicyEngine"
        private const val PLAY_STORE_PACKAGE = "com.android.vending"
    }
}