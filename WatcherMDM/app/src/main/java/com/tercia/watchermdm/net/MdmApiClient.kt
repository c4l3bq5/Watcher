package com.tercia.watchermdm.net

import okhttp3.Call
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

class MdmHttpException(val statusCode: Int, val bodyText: String) :
    IOException("HTTP $statusCode: $bodyText")

class MdmApiClient {

    private val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        .build()

    // Pool compartido con timeouts ajustados al heartbeat SSE del backend (ping cada 45 s)
    private val streamClient: OkHttpClient = client.newBuilder()
        .callTimeout(0, TimeUnit.MILLISECONDS)
        .readTimeout(95, TimeUnit.SECONDS)
        .pingInterval(0, TimeUnit.MILLISECONDS)
        .retryOnConnectionFailure(true)
        .build()

    fun enroll(baseUrl: String, req: EnrollRequest): EnrollResponse {
        val url = "${baseUrl.trimEnd('/')}/api/v1/enroll"
        val httpReq = Request.Builder()
            .url(url)
            .post(req.toJson().toString().toRequestBody(JSON_MEDIA_TYPE))
            .build()

        client.newCall(httpReq).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw MdmHttpException(resp.code, raw)
            val json = JSONObject(raw)
            return EnrollResponse(
                deviceId = json.getString("deviceId"),
                deviceToken = json.getString("deviceToken"),
                groupId = json.getString("groupId"),
                policyHash = json.optString("policyHash", ""),
                policy = json.optJSONObject("policy") ?: JSONObject(),
                serverTime = json.optString("serverTime", "")
            )
        }
    }

    fun checkin(baseUrl: String, deviceToken: String, req: CheckinRequest): CheckinResponse {
        val url = "${baseUrl.trimEnd('/')}/api/v1/checkin"
        val httpReq = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $deviceToken")
            .post(req.toJson().toString().toRequestBody(JSON_MEDIA_TYPE))
            .build()

        client.newCall(httpReq).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw MdmHttpException(resp.code, raw)
            val json = JSONObject(raw)

            val cmds = mutableListOf<CommandDto>()
            val cmdsArr = json.optJSONArray("commands")
            if (cmdsArr != null) {
                for (i in 0 until cmdsArr.length()) {
                    val c = cmdsArr.getJSONObject(i)
                    cmds.add(
                        CommandDto(
                            id = c.getString("id"),
                            type = c.getString("type"),
                            payload = c.optJSONObject("payload") ?: JSONObject()
                        )
                    )
                }
            }

            return CheckinResponse(
                serverTime = json.optString("serverTime", ""),
                mode = json.optString("mode", "managed"),
                displayName = json.optString("displayName", "").trim(),
                groupName = json.optString("groupName", "").trim(),
                assignedUser = json.optString("assignedUser", "").trim(),
                assignedEmail = json.optString("assignedEmail", "").trim(),
                policyHash = json.optString("policyHash", ""),
                policy = json.optJSONObject("policy"),
                contactsSyncEnabled = json.optBoolean("contactsSyncEnabled", false),
                contactsSyncAvailable = json.optBoolean("contactsSyncAvailable", false),
                latestContactsSyncId = json.optLong("latestContactsSyncId", 0L),
                commands = cmds
            )
        }
    }

    fun fetchCorporateContacts(baseUrl: String, deviceToken: String): List<CorporateContactDto> {
        val url = "${baseUrl.trimEnd('/')}/api/v1/agent/contacts"
        val httpReq = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $deviceToken")
            .get()
            .build()

        client.newCall(httpReq).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw MdmHttpException(resp.code, raw)
            val json = JSONObject(raw)
            val arr = json.optJSONArray("contacts") ?: return emptyList()
            val out = ArrayList<CorporateContactDto>(arr.length())
            for (i in 0 until arr.length()) {
                val item = arr.getJSONObject(i)
                val extId = item.optString("externalId", "").trim()
                val fullName = item.optString("fullName", "").trim()
                if (extId.isEmpty() || fullName.isEmpty()) continue
                out.add(
                    CorporateContactDto(
                        externalId = extId,
                        fullName = fullName,
                        phone = item.optString("phone", "").trim(),
                        email = item.optString("email", "").trim(),
                        department = item.optString("department", "").trim(),
                        jobTitle = item.optString("jobTitle", "").trim()
                    )
                )
            }
            return out
        }
    }

    fun uploadDiagnostics(baseUrl: String, deviceToken: String, payload: JSONObject): JSONObject {
        val url = "${baseUrl.trimEnd('/')}/api/v1/agent/diagnostics"
        val httpReq = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $deviceToken")
            .post(payload.toString().toRequestBody(JSON_MEDIA_TYPE))
            .build()

        client.newCall(httpReq).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw MdmHttpException(resp.code, raw)
            return if (raw.isBlank()) JSONObject() else JSONObject(raw)
        }
    }

    fun newStreamCall(baseUrl: String, deviceToken: String): Call {
        val url = "${baseUrl.trimEnd('/')}/api/v1/stream"
        val httpReq = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $deviceToken")
            .header("Accept", "text/event-stream")
            .header("Cache-Control", "no-cache")
            .header("Accept-Encoding", "identity")
            .get()
            .build()
        return streamClient.newCall(httpReq)
    }

    companion object {
        private val JSON_MEDIA_TYPE = "application/json; charset=utf-8".toMediaType()
    }
}