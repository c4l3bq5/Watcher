package com.tercia.watchermdm.sync

import android.Manifest
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.util.Log
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.admin.PolicyEngine
import com.tercia.watchermdm.contacts.ContactsSyncManager
import com.tercia.watchermdm.data.DeviceProfile
import com.tercia.watchermdm.data.DohHttpClient
import com.tercia.watchermdm.data.PlayClientFactory
import com.tercia.watchermdm.data.PlayFetcher
import com.tercia.watchermdm.diag.DiagnosticsCollector
import com.tercia.watchermdm.diag.WatcherLogRing
import com.tercia.watchermdm.install.SilentInstaller
import com.tercia.watchermdm.install.WatcherSelfUpdater
import com.tercia.watchermdm.net.CommandDto
import com.tercia.watchermdm.net.CommandResultDto
import com.tercia.watchermdm.net.MdmApiClient
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import com.tercia.watchermdm.location.LocationCollector
import com.tercia.watchermdm.location.LocationResult

data class DispatchSummary(
    val executedAny: Boolean,
    val forcePolicyResync: Boolean,
    val unenrolled: Boolean = false
)

class CommandDispatcher(
    private val context: Context,
    private val state: LocalStateStore,
    private val vault: MdmVault = MdmVault(context)
) {
    private val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)
    private val silentInstaller = SilentInstaller(context)
    private val downloadClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(120, TimeUnit.SECONDS)
        .build()

    fun dispatchAll(commands: List<CommandDto>): DispatchSummary {
        var executedAny = false
        var forcePolicyResync = false
        var unenrolled = false

        for (cmd in commands) {
            if (state.hasExecutedCommand(cmd.id)) {
                Log.d(TAG, "Comando ya ejecutado previamente, ignorando: ${cmd.id}")
                continue
            }

            val result = executeOne(cmd)
            if (cmd.type == "sync_policy") {
                forcePolicyResync = true
            }
            state.markCommandExecuted(cmd.id)
            state.enqueuePendingResult(result)
            executedAny = true
            if (cmd.type == "unenroll" && result.status == "ok") {
                // ACK pendiente: MdmSyncEngine reporta "ok" al servidor antes de limpiar vault y DO.
                unenrolled = true
                break
            }
        }
        return DispatchSummary(
            executedAny = executedAny,
            forcePolicyResync = forcePolicyResync,
            unenrolled = unenrolled
        )
    }

    /**
     * Paso final de unenroll tras confirmar el ACK al servidor:
     * retira Device Owner (si el SO lo permite), limpia credenciales/estado y detiene el servicio.
     */
    @Suppress("DEPRECATION")
    fun finalizeLocalUnenroll() {
        runCatching {
            if (dpm.isDeviceOwnerApp(context.packageName)) {
                dpm.clearDeviceOwnerApp(context.packageName)
                WatcherLogRing.log(context, TAG, "I", "clearDeviceOwnerApp ejecutado")
            }
        }.onFailure { err ->
            // En Android 12+ clearDeviceOwnerApp suele lanzar SecurityException en builds de producción;
            // no aborta: las restricciones ya fueron liberadas para permitir restablecimiento normal.
            val msg = WatcherLogRing.sanitize(err.message)
            Log.w(TAG, "clearDeviceOwnerApp no pudo completarse ($msg); continuando limpieza local")
            WatcherLogRing.log(context, TAG, "W", "clearDeviceOwnerApp omitido: $msg")
        }

        vault.clearEnrollment()
        vault.serverUrl = null
        state.clearAll()

        runCatching {
            context.stopService(Intent(context, MdmSyncService::class.java))
        }.onFailure { err ->
            Log.w(TAG, "Error deteniendo MdmSyncService tras unenroll: ${err.message}")
        }
        Log.i(TAG, "Desvinculación local completada; dispositivo en espera de aprovisionamiento")
    }

    private fun executeOne(cmd: CommandDto): CommandResultDto {
        return try {
            when (cmd.type) {
                "lock" -> {
                    if (!dpm.isAdminActive(admin)) {
                        failed(cmd.id, "device_admin_not_active")
                    } else {
                        dpm.lockNow()
                        ok(cmd.id, JSONObject().put("locked", true))
                    }
                }
                "force_checkin" -> ok(cmd.id, JSONObject().put("ack", true))
                "sync_policy" -> {
                    state.appliedPolicyHash = ""
                    ok(cmd.id, JSONObject().put("policyReset", true))
                }
                "update_watcher" -> {
                    // Auto-actualización del agente: descarga + SHA-256 + instalación
                    // silenciosa (Device Owner). El proceso muere al instalarse;
                    // PackageReplacedReceiver vuelve a lanzar la sincronización.
                    val updater = WatcherSelfUpdater(context)
                    val targetCode = cmd.payload.optLong("versionCode", 0L)
                    if (updater.isUpToDate(targetCode)) {
                        ok(cmd.id, JSONObject().put("upToDate", true).put("versionCode", targetCode))
                    } else {
                        val file = updater.downloadAndInstall(
                            path = cmd.payload.optString("path", "/public/watcher-latest.apk"),
                            expectedSha256 = cmd.payload.optString("sha256", "")
                        )
                        Log.i(TAG, "Actualización enviada a PackageInstaller: ${file.name}")
                        ok(
                            cmd.id,
                            JSONObject()
                                .put("installing", true)
                                .put("targetVersion", cmd.payload.optString("versionName", ""))
                                .put("file", file.name)
                        )
                    }
                }
                "install_app" -> handleInstallApp(cmd)
                "sync_contacts" -> handleSyncContacts(cmd)
                "locate" -> handleLocate(cmd)
                "collect_diagnostics" -> handleCollectDiagnostics(cmd)
                "reboot" -> {
                    if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.N && dpm.isDeviceOwnerApp(context.packageName)) {
                        dpm.reboot(admin)
                        ok(cmd.id, JSONObject().put("rebooting", true))
                    } else {
                        failed(cmd.id, "reboot_requires_device_owner")
                    }
                }
                "unenroll" -> {
                    // 1) Liberar todas las restricciones, lock task, FRP y apps ocultas/suspendidas.
                    PolicyEngine(context, state, vault).releaseAllRestrictions()
                    // 2) Devolver ok para que MdmSyncEngine envíe ACK antes de limpiar credenciales/DO.
                    ok(
                        cmd.id,
                        JSONObject()
                            .put("unenrolled", true)
                            .put("restrictionsCleared", true)
                    )
                }
                "wipe", "release_owner" -> {
                    // Deshabilitado intencionalmente hasta cerrar consola + doble confirmación
                    failed(cmd.id, "command_disabled_in_agent")
                }
                else -> failed(cmd.id, "unsupported_command:${cmd.type}")
            }
        } catch (e: Exception) {
            val cleanMsg = WatcherLogRing.sanitize(e.message).ifBlank { "execution_error" }
            Log.e(TAG, "Error ejecutando ${cmd.type} (${cmd.id})", e)
            WatcherLogRing.log(context, TAG, "E", "cmd=${cmd.type} error=$cleanMsg")
            failed(cmd.id, cleanMsg)
        }
    }

    private fun handleCollectDiagnostics(cmd: CommandDto): CommandResultDto {
        val baseUrl = vault.serverUrl?.trimEnd('/')
        val token = vault.deviceToken
        if (baseUrl.isNullOrBlank() || token.isNullOrBlank()) {
            return failed(cmd.id, "device_not_enrolled")
        }
        val bundle = DiagnosticsCollector.collect(context, state, dpm, admin)
        val sizeBytes = bundle.toString().toByteArray(Charsets.UTF_8).size
        MdmApiClient().uploadDiagnostics(baseUrl, token, bundle)
        WatcherLogRing.log(context, TAG, "I", "Diagnóstico remoto subido ($sizeBytes bytes)")
        return ok(
            cmd.id,
            JSONObject()
                .put("uploaded", true)
                .put("bytes", sizeBytes)
        )
    }

    private fun handleSyncContacts(cmd: CommandDto): CommandResultDto {
        val baseUrl = vault.serverUrl?.trimEnd('/')
        val token = vault.deviceToken
        if (baseUrl.isNullOrBlank() || token.isNullOrBlank()) {
            return failed(cmd.id, "device_not_enrolled")
        }
        if (!dpm.isDeviceOwnerApp(context.packageName)) {
            return failed(cmd.id, "device_owner_required")
        }

        val requiredPermissions = listOf(
            Manifest.permission.READ_CONTACTS,
            Manifest.permission.WRITE_CONTACTS
        )
        for (perm in requiredPermissions) {
            val granted = dpm.setPermissionGrantState(
                admin,
                context.packageName,
                perm,
                DevicePolicyManager.PERMISSION_GRANT_STATE_GRANTED
            )
            if (!granted) {
                return failed(cmd.id, "permission_grant_failed:$perm")
            }
        }

        val contacts = MdmApiClient().fetchCorporateContacts(baseUrl, token)
        val summary = ContactsSyncManager(context).sync(contacts)
        return ok(
            cmd.id,
            JSONObject()
                .put("synced", summary.synced)
                .put("created", summary.created)
                .put("updated", summary.updated)
                .put("deleted", summary.deleted)
        )
    }

    private fun handleLocate(cmd: CommandDto): CommandResultDto {
        return when (val res = LocationCollector(context, dpm, admin).collect()) {
            is LocationResult.Success -> {
                val json = JSONObject()
                    .put("lat", res.lat)
                    .put("lon", res.lon)
                    .put("accuracy", res.accuracy)
                    .put("provider", res.provider)
                    .put("recordedAt", res.recordedAt)
                    .put("isFresh", res.isFresh)
                if (res.battery != null) {
                    json.put("battery", res.battery)
                }
                ok(cmd.id, json)
            }
            is LocationResult.Failure -> failed(cmd.id, res.reason)
        }
    }

    private fun handleInstallApp(cmd: CommandDto): CommandResultDto {
        val packageName = cmd.payload.optString("packageName", "").trim()
        val rawUrl = cmd.payload.optString("url", "").trim()
        val source = cmd.payload.optString("source", "").trim().lowercase()

        if (source == "gplay" || source == "play_store" || rawUrl.isBlank()) {
            return handleInstallFromPlay(cmd.id, packageName)
        }
        return handleInstallFromUrl(cmd.id, packageName, rawUrl, cmd.payload.optString("sha256", "").trim().lowercase())
    }

    private fun handleInstallFromPlay(commandId: String, packageName: String): CommandResultDto {
        if (packageName.isBlank()) {
            return failed(commandId, "missing_package_name")
        }

        val downloadDir = File(context.cacheDir, "gplay_install/${commandId}_${System.currentTimeMillis()}")
        return try {
            val profileJson = DeviceProfile.collect(context)
            val playProfile = PlayClientFactory.profileFromJson(profileJson)
            val httpClient = DohHttpClient.sharedClient
            val playClient = PlayClientFactory.createAnonymousClient(
                profile = playProfile,
                httpClient = httpClient
            )
            val fetcher = PlayFetcher(playClient, downloadDir, httpClient)

            val (app, apks) = runBlocking {
                val details = fetcher.getAppDetails(packageName)
                val files = fetcher.downloadApp(details)
                details to files
            }

            if (apks.isEmpty()) {
                return failed(commandId, "gplay_no_apks_returned")
            }

            val outcome = silentInstaller.installAndWait(
                apks = apks,
                packageName = packageName
            )
            if (outcome.isSuccess) {
                ok(
                    commandId,
                    JSONObject()
                        .put("installed", true)
                        .put("source", "gplay")
                        .put("packageName", packageName)
                        .put("versionCode", app.versionCode)
                        .put("versionName", app.versionName)
                        .put("filesCount", apks.size)
                )
            } else {
                val detail = outcome.message?.takeIf { it.isNotBlank() } ?: statusLabel(outcome.status)
                failed(commandId, "install_failed:${outcome.status}:$detail")
            }
        } finally {
            downloadDir.deleteRecursively()
        }
    }

    private fun handleInstallFromUrl(
        commandId: String,
        packageName: String,
        rawUrl: String,
        expectedSha256: String
    ): CommandResultDto {
        val resolvedUrl = if (rawUrl.startsWith("/")) {
            val baseUrl = vault.serverUrl?.trimEnd('/')
            if (baseUrl.isNullOrBlank()) {
                return failed(commandId, "missing_server_url")
            }
            "$baseUrl$rawUrl"
        } else {
            rawUrl
        }

        val tempFile = File.createTempFile("watcher_install_", ".apk", context.cacheDir)
        return try {
            val actualSha256 = downloadApk(resolvedUrl, tempFile)
            if (expectedSha256.isNotEmpty() && actualSha256 != expectedSha256) {
                return failed(commandId, "sha256_mismatch:expected=$expectedSha256,actual=$actualSha256")
            }

            val outcome = silentInstaller.installAndWait(
                apks = listOf(tempFile),
                packageName = packageName.ifBlank { null }
            )
            if (outcome.isSuccess) {
                ok(
                    commandId,
                    JSONObject()
                        .put("installed", true)
                        .put("source", "url")
                        .put("packageName", packageName)
                        .put("sha256", actualSha256)
                )
            } else {
                val detail = outcome.message?.takeIf { it.isNotBlank() } ?: statusLabel(outcome.status)
                failed(commandId, "install_failed:${outcome.status}:$detail")
            }
        } finally {
            if (tempFile.exists()) {
                tempFile.delete()
            }
        }
    }

    private fun downloadApk(url: String, destFile: File): String {
        val req = Request.Builder().url(url).get().build()
        downloadClient.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                throw IllegalStateException("download_http_${resp.code}")
            }
            val body = resp.body ?: throw IllegalStateException("empty_response_body")
            val digest = MessageDigest.getInstance("SHA-256")
            body.byteStream().use { input ->
                destFile.outputStream().use { output ->
                    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
                    while (true) {
                        val read = input.read(buffer)
                        if (read == -1) break
                        digest.update(buffer, 0, read)
                        output.write(buffer, 0, read)
                    }
                    output.flush()
                }
            }
            return digest.digest().joinToString("") { "%02x".format(it) }
        }
    }

    private fun statusLabel(status: Int): String = when (status) {
        PackageInstaller.STATUS_PENDING_USER_ACTION -> "pending_user_action"
        PackageInstaller.STATUS_FAILURE_ABORTED -> "aborted"
        PackageInstaller.STATUS_FAILURE_BLOCKED -> "blocked"
        PackageInstaller.STATUS_FAILURE_CONFLICT -> "conflict"
        PackageInstaller.STATUS_FAILURE_INCOMPATIBLE -> "incompatible"
        PackageInstaller.STATUS_FAILURE_INVALID -> "invalid_apk"
        PackageInstaller.STATUS_FAILURE_STORAGE -> "insufficient_storage"
        else -> "failure"
    }

    private fun ok(id: String, detail: JSONObject) =
        CommandResultDto(commandId = id, status = "ok", result = detail)

    private fun failed(id: String, reason: String) =
        CommandResultDto(commandId = id, status = "failed", result = JSONObject().put("reason", reason))

    companion object {
        private const val TAG = "WatcherCmdDispatch"
    }
}