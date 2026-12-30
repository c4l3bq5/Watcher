package com.tercia.watchermdm.store

import android.content.Context
import com.tercia.watchermdm.net.CommandResultDto
import org.json.JSONArray
import org.json.JSONObject

class LocalStateStore(context: Context) {

    private val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    var appliedPolicyHash: String
        get() = prefs.getString(KEY_POLICY_HASH, "") ?: ""
        set(value) = prefs.edit().putString(KEY_POLICY_HASH, value).apply()

    var lastPolicyJson: String
        get() = prefs.getString(KEY_POLICY_JSON, "{}") ?: "{}"
        set(value) = prefs.edit().putString(KEY_POLICY_JSON, value).apply()

    var corporateLinksJson: String
        get() = prefs.getString(KEY_CORPORATE_LINKS_JSON, "{}") ?: "{}"
        set(value) = prefs.edit().putString(KEY_CORPORATE_LINKS_JSON, value).apply()

    var customLauncherEnabled: Boolean
        get() = prefs.getBoolean(KEY_CUSTOM_LAUNCHER_ENABLED, false)
        set(value) = prefs.edit().putBoolean(KEY_CUSTOM_LAUNCHER_ENABLED, value).apply()

    var launcherAllowedPackagesJson: String
        get() = prefs.getString(KEY_LAUNCHER_ALLOWED_PACKAGES_JSON, "[]") ?: "[]"
        set(value) = prefs.edit().putString(KEY_LAUNCHER_ALLOWED_PACKAGES_JSON, value).apply()

    /** Local light/dark preference for the corporate launcher UI (no backend/policy). */
    var launcherDarkMode: Boolean
        get() = prefs.getBoolean(KEY_LAUNCHER_DARK_MODE, true)
        set(value) = prefs.edit().putBoolean(KEY_LAUNCHER_DARK_MODE, value).apply()

    var checkinIntervalSec: Int
        get() = prefs.getInt(KEY_CHECKIN_SEC, 300).coerceIn(30, 3600)
        set(value) = prefs.edit().putInt(KEY_CHECKIN_SEC, value.coerceIn(30, 3600)).apply()

    var lastSentAppsHash: String
        get() = prefs.getString(KEY_APPS_HASH, "") ?: ""
        set(value) = prefs.edit().putString(KEY_APPS_HASH, value).apply()

    var lastCheckinEpochMs: Long
        get() = prefs.getLong(KEY_LAST_CHECKIN_MS, 0L)
        set(value) = prefs.edit().putLong(KEY_LAST_CHECKIN_MS, value).apply()

    var managedHiddenPackagesJson: String
        get() = prefs.getString("managed_hidden_packages_json", "[]") ?: "[]"
        set(value) = prefs.edit().putString("managed_hidden_packages_json", value).apply()

    var managedSuspendedPackagesJson: String
        get() = prefs.getString("managed_suspended_packages_json", "[]") ?: "[]"
        set(value) = prefs.edit().putString("managed_suspended_packages_json", value).apply()

    var managedUninstallBlockedPackagesJson: String
        get() = prefs.getString("managed_uninstall_blocked_packages_json", "[]") ?: "[]"
        set(value) = prefs.edit().putString("managed_uninstall_blocked_packages_json", value).apply()

    var appliedWallpaperSha256: String
        get() = prefs.getString("applied_wallpaper_sha256", "") ?: ""
        set(value) = prefs.edit().putString("applied_wallpaper_sha256", value).apply()

    var deviceDisplayName: String
        get() = prefs.getString("device_display_name", "") ?: ""
        set(value) = prefs.edit().putString("device_display_name", value).apply()

    var deviceGroupName: String
        get() = prefs.getString("device_group_name", "") ?: ""
        set(value) = prefs.edit().putString("device_group_name", value).apply()

    var assignedUser: String
        get() = prefs.getString("assigned_user", "") ?: ""
        set(value) = prefs.edit().putString("assigned_user", value).apply()

    var assignedEmail: String
        get() = prefs.getString("assigned_email", "") ?: ""
        set(value) = prefs.edit().putString("assigned_email", value).apply()

    var launcherWasForeground: Boolean
        get() = prefs.getBoolean(KEY_LAUNCHER_WAS_FOREGROUND, false)
        set(value) {
            prefs.edit().putBoolean(KEY_LAUNCHER_WAS_FOREGROUND, value).commit()
        }

    @Synchronized
    fun hasExecutedCommand(commandId: String): Boolean {
        return readExecutedIds().contains(commandId)
    }

    @Synchronized
    fun markCommandExecuted(commandId: String) {
        val list = readExecutedIds()
        if (!list.contains(commandId)) {
            list.add(commandId)
            while (list.size > MAX_EXECUTED_HISTORY) {
                list.removeAt(0)
            }
            val arr = JSONArray()
            list.forEach { arr.put(it) }
            prefs.edit().putString(KEY_EXECUTED_IDS, arr.toString()).apply()
        }
    }

    @Synchronized
    fun enqueuePendingResult(result: CommandResultDto) {
        val current = getPendingResults().filterNot { it.commandId == result.commandId }.toMutableList()
        current.add(result)
        savePendingResults(current)
    }

    @Synchronized
    fun getPendingResults(): List<CommandResultDto> {
        val raw = prefs.getString(KEY_PENDING_RESULTS, "[]") ?: "[]"
        val out = mutableListOf<CommandResultDto>()
        try {
            val arr = JSONArray(raw)
            for (i in 0 until arr.length()) {
                val obj = arr.getJSONObject(i)
                out.add(
                    CommandResultDto(
                        commandId = obj.getString("commandId"),
                        status = obj.getString("status"),
                        result = obj.optJSONObject("result") ?: JSONObject()
                    )
                )
            }
        } catch (_: Exception) {
            return emptyList()
        }
        return out
    }

    @Synchronized
    fun removePendingResults(sentIds: Set<String>) {
        if (sentIds.isEmpty()) return
        val remaining = getPendingResults().filterNot { it.commandId in sentIds }
        savePendingResults(remaining)
    }

    private fun savePendingResults(items: List<CommandResultDto>) {
        val arr = JSONArray()
        items.forEach { item ->
            arr.put(
                JSONObject()
                    .put("commandId", item.commandId)
                    .put("status", item.status)
                    .put("result", item.result)
            )
        }
        prefs.edit().putString(KEY_PENDING_RESULTS, arr.toString()).apply()
    }

    private fun readExecutedIds(): MutableList<String> {
        val raw = prefs.getString(KEY_EXECUTED_IDS, "[]") ?: "[]"
        val out = mutableListOf<String>()
        try {
            val arr = JSONArray(raw)
            for (i in 0 until arr.length()) {
                out.add(arr.getString(i))
            }
        } catch (_: Exception) {
            return mutableListOf()
        }
        return out
    }

    companion object {
        private const val PREFS_NAME = "watcher_mdm_state"
        private const val KEY_POLICY_HASH = "applied_policy_hash"
        private const val KEY_POLICY_JSON = "last_policy_json"
        private const val KEY_CHECKIN_SEC = "checkin_interval_sec"
        private const val KEY_APPS_HASH = "last_sent_apps_hash"
        private const val KEY_LAST_CHECKIN_MS = "last_checkin_ms"
        private const val KEY_EXECUTED_IDS = "executed_command_ids"
        private const val KEY_PENDING_RESULTS = "pending_command_results"
        private const val KEY_CORPORATE_LINKS_JSON = "corporate_links_json"
        private const val KEY_CUSTOM_LAUNCHER_ENABLED = "custom_launcher_enabled"
        private const val KEY_LAUNCHER_ALLOWED_PACKAGES_JSON = "launcher_allowed_packages_json"
        private const val KEY_LAUNCHER_DARK_MODE = "launcher_dark_mode"
        private const val KEY_LAUNCHER_WAS_FOREGROUND = "launcher_was_foreground"
        private const val MAX_EXECUTED_HISTORY = 200
    }
}