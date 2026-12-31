package com.tercia.watchermdm.net

import org.json.JSONArray
import org.json.JSONObject

data class DeviceAppDto(
    val packageName: String,
    val versionCode: Long,
    val versionName: String?,
    val label: String? = null,
    val isSystem: Boolean? = null,
    val isLaunchable: Boolean? = null,
    val isHidden: Boolean? = null
)

data class CommandDto(
    val id: String,
    val type: String,
    val payload: JSONObject
)

data class CommandResultDto(
    val commandId: String,
    val status: String, // "ok" | "failed"
    val result: JSONObject = JSONObject()
)

data class PolicyRuleOutcomeDto(
    val ruleKey: String,
    val status: String, // "ok" | "failed" | "skipped"
    val errorClass: String = "",
    val errorMessage: String = ""
)

data class EnrollRequest(
    val enrollmentToken: String,
    val hardwareId: String,
    val displayName: String,
    val manufacturer: String,
    val model: String,
    val sdk: Int,
    val abis: List<String>,
    val watcherVersion: String,
    val watcherVersionCode: Long = 0L,
    val isDeviceOwner: Boolean
) {
    fun toJson(): JSONObject = JSONObject()
        .put("enrollmentToken", enrollmentToken)
        .put("hardwareId", hardwareId)
        .put("displayName", displayName)
        .put("manufacturer", manufacturer)
        .put("model", model)
        .put("sdk", sdk)
        .put("abis", JSONArray(abis))
        .put("watcherVersion", watcherVersion)
        .put("watcherVersionCode", watcherVersionCode)
        .put("isDeviceOwner", isDeviceOwner)
}

data class EnrollResponse(
    val deviceId: String,
    val deviceToken: String,
    val groupId: String,
    val policyHash: String,
    val policy: JSONObject,
    val serverTime: String
)

data class CheckinRequest(
    val batteryLevel: Int?,
    val watcherVersion: String,
    val watcherVersionCode: Long = 0L,
    val isDeviceOwner: Boolean,
    val sdk: Int,
    val abis: List<String>,
    val appliedPolicyHash: String,
    val appsHash: String,
    val apps: List<DeviceAppDto>?, // null cuando appsHash no cambió
    val contactsHash: String,
    val deviceTimeUnix: Long,
    val commandResults: List<CommandResultDto>,
    val policyOutcomes: List<PolicyRuleOutcomeDto> = emptyList()
) {
    fun toJson(): JSONObject {
        val obj = JSONObject()
            .put("watcherVersion", watcherVersion)
            .put("watcherVersionCode", watcherVersionCode)
            .put("isDeviceOwner", isDeviceOwner)
            .put("sdk", sdk)
            .put("abis", JSONArray(abis))
            .put("appliedPolicyHash", appliedPolicyHash)
            .put("appsHash", appsHash)
            .put("contactsHash", contactsHash)
            .put("deviceTimeUnix", deviceTimeUnix)

        if (batteryLevel != null) {
            obj.put("batteryLevel", batteryLevel)
        }
        if (apps != null) {
            val appsArr = JSONArray()
            apps.forEach { a ->
                val item = JSONObject()
                    .put("package", a.packageName)
                    .put("versionCode", a.versionCode)
                if (!a.versionName.isNullOrEmpty()) {
                    item.put("versionName", a.versionName)
                }
                if (!a.label.isNullOrBlank()) {
                    item.put("appLabel", a.label)
                }
                if (a.isSystem != null) {
                    item.put("isSystem", a.isSystem)
                }
                if (a.isLaunchable != null) {
                    item.put("isLaunchable", a.isLaunchable)
                }
                if (a.isHidden != null) {
                    item.put("isHidden", a.isHidden)
                }
                appsArr.put(item)
            }
            obj.put("apps", appsArr)
        }
        if (commandResults.isNotEmpty()) {
            val resArr = JSONArray()
            commandResults.forEach { r ->
                resArr.put(
                    JSONObject()
                        .put("commandId", r.commandId)
                        .put("status", r.status)
                        .put("result", r.result)
                )
            }
            obj.put("commandResults", resArr)
        }
        if (policyOutcomes.isNotEmpty()) {
            val outArr = JSONArray()
            policyOutcomes.forEach { o ->
                val item = JSONObject()
                    .put("ruleKey", o.ruleKey)
                    .put("status", o.status)
                if (o.errorClass.isNotBlank()) item.put("errorClass", o.errorClass)
                if (o.errorMessage.isNotBlank()) item.put("errorMessage", o.errorMessage)
                outArr.put(item)
            }
            obj.put("policyOutcomes", outArr)
        }
        return obj
    }
}

data class CorporateContactDto(
    val externalId: String,
    val fullName: String,
    val phone: String,
    val email: String,
    val department: String,
    val jobTitle: String
)

data class CheckinResponse(
    val serverTime: String,
    val mode: String,
    val displayName: String = "",
    val groupName: String = "",
    val assignedUser: String = "",
    val assignedEmail: String = "",
    val policyHash: String,
    val policy: JSONObject?, // presente solo si cambió policyHash
    val contactsSyncEnabled: Boolean,
    val contactsSyncAvailable: Boolean,
    val latestContactsSyncId: Long,
    val commands: List<CommandDto>
)