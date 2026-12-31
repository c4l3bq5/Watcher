package com.tercia.watchermdm.sync

import android.annotation.SuppressLint
import android.content.Context
import android.os.BatteryManager
import android.os.Build
import android.util.Log
import androidx.core.content.pm.PackageInfoCompat
import com.tercia.watchermdm.admin.PolicyEngine
import com.tercia.watchermdm.apps.AppInventory
import com.tercia.watchermdm.diag.WatcherLogRing
import com.tercia.watchermdm.net.CheckinRequest
import com.tercia.watchermdm.net.EnrollRequest
import com.tercia.watchermdm.net.MdmApiClient
import com.tercia.watchermdm.net.MdmHttpException
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import java.util.concurrent.locks.ReentrantLock

class MdmSyncEngine(
    private val context: Context,
    private val api: MdmApiClient = MdmApiClient()
) {

    private val vault = MdmVault(context)
    private val state = LocalStateStore(context)
    private val policyEngine = PolicyEngine(context)
    private val dispatcher = CommandDispatcher(context, state, vault)
    private val checkinLock = ReentrantLock()

    fun enroll(serverUrl: String, enrollmentToken: String, displayName: String = ""): Result<String> {
        return runCatching {
            val req = EnrollRequest(
                enrollmentToken = enrollmentToken.trim(),
                hardwareId = resolveHardwareId(),
                displayName = displayName.ifBlank { "${Build.MANUFACTURER} ${Build.MODEL}".trim() },
                manufacturer = Build.MANUFACTURER.orEmpty(),
                model = Build.MODEL.orEmpty(),
                sdk = Build.VERSION.SDK_INT,
                abis = Build.SUPPORTED_ABIS.toList(),
                watcherVersion = currentWatcherVersion(),
                watcherVersionCode = currentWatcherVersionCode(),
                isDeviceOwner = policyEngine.isDeviceOwner()
            )

            val res = api.enroll(serverUrl, req)
            vault.serverUrl = serverUrl
            vault.deviceId = res.deviceId
            vault.groupId = res.groupId
            vault.deviceToken = res.deviceToken

            val outcome = policyEngine.apply(res.policy)
            state.checkinIntervalSec = outcome.checkinIntervalSec
            state.lastPolicyJson = res.policy.toString()
            state.desiredPolicyHash = res.policyHash
            state.savePolicyOutcomes(outcome.outcomes)
            state.appliedPolicyHash = if (outcome.fullyApplied) res.policyHash else ""
            state.recordSyncEvent("enroll", "ok deviceId=${res.deviceId} fullyApplied=${outcome.fullyApplied}")
            WatcherLogRing.log(context, TAG, "I", "Enrolado OK deviceId=${res.deviceId} policyApplied=${outcome.fullyApplied}")

            Log.i(TAG, "Enrolado OK -> deviceId=${res.deviceId}, groupId=${res.groupId}")
            res.deviceId
        }.onFailure { err ->
            val msg = WatcherLogRing.sanitize(err.message)
            state.recordSyncEvent("enroll_error", msg)
            WatcherLogRing.log(context, TAG, "E", "Error enroll: $msg")
        }
    }

    fun runCheckin(allowFollowUp: Boolean = true): Result<Int> {
        checkinLock.lock()
        try {
            return runCheckinInternal(allowFollowUp)
        } finally {
            checkinLock.unlock()
        }
    }

    private fun runCheckinInternal(allowFollowUp: Boolean): Result<Int> {
        val baseUrl = vault.serverUrl
        val token = vault.deviceToken
        if (baseUrl.isNullOrBlank() || token.isNullOrBlank()) {
            return Result.failure(IllegalStateException("Dispositivo no enrolado"))
        }

        return runCatching {
            val snapshot = AppInventory.collect(context)
            val appsChanged = snapshot.hash != state.lastSentAppsHash
            val pendingResults = state.getPendingResults()

            val req = CheckinRequest(
                batteryLevel = readBatteryLevel(),
                watcherVersion = currentWatcherVersion(),
                watcherVersionCode = currentWatcherVersionCode(),
                isDeviceOwner = policyEngine.isDeviceOwner(),
                sdk = Build.VERSION.SDK_INT,
                abis = Build.SUPPORTED_ABIS.toList(),
                appliedPolicyHash = state.appliedPolicyHash,
                appsHash = snapshot.hash,
                apps = if (appsChanged) snapshot.apps else null,
                contactsHash = "",
                deviceTimeUnix = System.currentTimeMillis() / 1000L,
                commandResults = pendingResults,
                policyOutcomes = state.getPolicyOutcomes()
            )

            val res = api.checkin(baseUrl, token, req)
            state.lastCheckinEpochMs = System.currentTimeMillis()
            state.desiredPolicyHash = res.policyHash
            state.deviceDisplayName = res.displayName
            state.deviceGroupName = res.groupName
            state.assignedUser = res.assignedUser
            state.assignedEmail = res.assignedEmail

            // Limpia resultados pendientes solo tras confirmación HTTP 200
            if (pendingResults.isNotEmpty()) {
                state.removePendingResults(pendingResults.map { it.commandId }.toSet())
            }
            if (appsChanged) {
                state.lastSentAppsHash = snapshot.hash
            }

            if (state.unenrollAckPending) {
                dispatcher.finalizeLocalUnenroll()
                Log.i(TAG, "ACK pendiente de unenroll confirmado; limpieza local ejecutada")
                return@runCatching state.checkinIntervalSec
            }

            if (res.policy != null) {
                val outcome = policyEngine.apply(res.policy)
                state.checkinIntervalSec = outcome.checkinIntervalSec
                state.lastPolicyJson = res.policy.toString()
                state.savePolicyOutcomes(outcome.outcomes)
                if (outcome.fullyApplied) {
                    state.appliedPolicyHash = res.policyHash
                } else {
                    state.appliedPolicyHash = ""
                }
            }

            val summary = dispatcher.dispatchAll(res.commands)
            state.recordSyncEvent("checkin", "mode=${res.mode} cmds=${res.commands.size} appsSent=$appsChanged")
            WatcherLogRing.log(context, TAG, "I", "Check-in OK cmds=${res.commands.size} policyHash=${res.policyHash.take(8)}")
            if (summary.unenrolled) {
                // Reporta ACK "ok" de unenroll ANTES de borrar credenciales y retirar Device Owner.
                state.unenrollAckPending = true
                val ackResult = runCheckinInternal(allowFollowUp = false)
                val ackErr = ackResult.exceptionOrNull()
                if (ackErr is MdmHttpException && ackErr.statusCode == 401) {
                    dispatcher.finalizeLocalUnenroll()
                    Log.i(TAG, "Backend ya había desvinculado (401); limpieza local ejecutada")
                } else if (ackResult.isFailure) {
                    Log.w(TAG, "No se pudo confirmar ACK de unenroll aún; se reintentará en el próximo check-in: ${ackErr?.message}")
                }
                return@runCatching state.checkinIntervalSec
            }
            // Si ejecutamos órdenes, reportamos el resultado de inmediato sin esperar 5 min
            if (allowFollowUp && (summary.executedAny || summary.forcePolicyResync)) {
                runCheckinInternal(allowFollowUp = false)
            }

            Log.i(TAG, "Check-in OK -> mode=${res.mode}, cmds=${res.commands.size}, appsSent=$appsChanged")
            state.checkinIntervalSec
        }.onFailure { err ->
            val msg = WatcherLogRing.sanitize(err.message)
            state.recordSyncEvent("checkin_error", msg)
            WatcherLogRing.log(context, TAG, "W", "Check-in falló: $msg")
            if (err is MdmHttpException && err.statusCode == 401) {
                if (state.unenrollAckPending) {
                    dispatcher.finalizeLocalUnenroll()
                    Log.i(TAG, "Token revocado (401) con unenroll pendiente; limpieza local completada")
                } else {
                    Log.e(TAG, "Token rechazado (401); equipo desautorizado en backend")
                }
            } else {
                Log.w(TAG, "Error en check-in: ${err.message}")
            }
        }
    }

    @SuppressLint("MissingPermission", "HardwareIds")
    private fun resolveHardwareId(): String {
        if (policyEngine.isDeviceOwner() && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            try {
                val serial = Build.getSerial()
                if (!serial.isNullOrBlank() && !serial.equals("unknown", ignoreCase = true)) {
                    return serial
                }
            } catch (e: SecurityException) {
                Log.w(TAG, "Sin permiso para Build.getSerial(), usando fallback: ${e.message}")
            }
        }
        return vault.getOrCreateFallbackHardwareId()
    }

    private fun readBatteryLevel(): Int? {
        val bm = context.getSystemService(Context.BATTERY_SERVICE) as? BatteryManager ?: return null
        val pct = bm.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
        return if (pct in 0..100) pct else null
    }

    private fun currentWatcherVersion(): String {
        return try {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName ?: "0.1.0"
        } catch (_: Exception) {
            "0.1.0"
        }
    }

    private fun currentWatcherVersionCode(): Long {
        return try {
            val info = context.packageManager.getPackageInfo(context.packageName, 0)
            PackageInfoCompat.getLongVersionCode(info)
        } catch (_: Exception) {
            0L
        }
    }

    companion object {
        private const val TAG = "WatcherSyncEngine"
    }
}