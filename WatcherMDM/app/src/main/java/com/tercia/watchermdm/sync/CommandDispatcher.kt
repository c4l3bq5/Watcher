package com.tercia.watchermdm.sync

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.util.Log
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.net.CommandDto
import com.tercia.watchermdm.net.CommandResultDto
import com.tercia.watchermdm.store.LocalStateStore
import org.json.JSONObject

data class DispatchSummary(
    val executedAny: Boolean,
    val forcePolicyResync: Boolean
)

class CommandDispatcher(
    private val context: Context,
    private val state: LocalStateStore
) {
    private val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)

    fun dispatchAll(commands: List<CommandDto>): DispatchSummary {
        var executedAny = false
        var forcePolicyResync = false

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
        }
        return DispatchSummary(executedAny = executedAny, forcePolicyResync = forcePolicyResync)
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
                "wipe", "release_owner" -> {
                    // Deshabilitado intencionalmente hasta cerrar consola + doble confirmación
                    failed(cmd.id, "command_disabled_in_agent")
                }
                else -> failed(cmd.id, "unsupported_command:${cmd.type}")
            }
        } catch (e: Exception) {
            Log.e(TAG, "Error ejecutando ${cmd.type} (${cmd.id})", e)
            failed(cmd.id, e.message ?: "execution_error")
        }
    }

    private fun ok(id: String, detail: JSONObject) =
        CommandResultDto(commandId = id, status = "ok", result = detail)

    private fun failed(id: String, reason: String) =
        CommandResultDto(commandId = id, status = "failed", result = JSONObject().put("reason", reason))

    companion object {
        private const val TAG = "WatcherCmdDispatch"
    }
}