package com.tercia.watchermdm.data

import android.util.Log
import com.aurora.gplayapi.PlayClient
import com.aurora.gplayapi.device.DeviceProfile as PlayDeviceProfile
import com.aurora.gplayapi.device.DeviceRegistry
import com.aurora.gplayapi.engine.OkHttpEngine
import com.aurora.gplayapi.session.DefaultPlaySessions
import okhttp3.OkHttpClient
import org.json.JSONObject
import java.util.Locale
import java.util.Properties

object PlayClientFactory {

    private const val TAG = "WatcherWhatsApp"

    // Exact mapping between DeviceProfile.collect() JSON keys and
    // DeviceRegistry.default.toProperties() keys.
    // Note: "type" (Build.TYPE) and "tags" (Build.TAGS) are not present in
    // DeviceRegistry.default.toProperties() and are therefore ignored here.
    private val STRING_KEY_MAP = mapOf(
        "manufacturer" to "Build.MANUFACTURER",
        "model" to "Build.MODEL",
        "androidRelease" to "Build.VERSION.RELEASE",
        "fingerprint" to "Build.FINGERPRINT",
        "device" to "Build.DEVICE",
        "product" to "Build.PRODUCT",
        "brand" to "Build.BRAND",
        "hardware" to "Build.HARDWARE",
        "buildId" to "Build.ID",
        "bootloader" to "Build.BOOTLOADER",
        "radio" to "Build.RADIO"
    )

    private val INT_KEY_MAP = mapOf(
        "sdk" to "Build.VERSION.SDK_INT",
        "density" to "Screen.Density",
        "widthPx" to "Screen.Width",
        "heightPx" to "Screen.Height",
        "glVersion" to "GL.Version"
    )

    private val LIST_KEY_MAP = mapOf(
        "abis" to "Platforms",
        "features" to "Features",
        "sharedLibraries" to "SharedLibraries"
    )

    fun buildCustomProfile(
        id: String,
        manufacturer: String,
        model: String,
        sdkInt: Int,
        androidRelease: String,
        abis: List<String>,
        densityDpi: Int,
        widthPx: Int,
        heightPx: Int,
        fingerprint: String? = null,
        device: String? = null,
        product: String? = null,
        brand: String? = null,
        hardware: String? = null,
        buildId: String? = null,
        bootloader: String? = null,
        radio: String? = null,
        features: List<String>? = null,
        sharedLibraries: List<String>? = null,
        glVersion: Int? = null
    ): PlayDeviceProfile {
        val cleanAbis = abis.map { it.trim() }.filter { it.isNotEmpty() }
        require(cleanAbis.isNotEmpty()) { "La lista de ABIs no puede estar vacía" }

        val props = DeviceRegistry.default.toProperties()
        val baseKeys = props.stringPropertyNames()

        props.setIfBaseKey(baseKeys, "UserReadableName", "$manufacturer $model")
        props.setIfBaseKey(baseKeys, "Build.MANUFACTURER", manufacturer)
        props.setIfBaseKey(baseKeys, "Build.MODEL", model)
        props.setIfBaseKey(baseKeys, "Build.VERSION.SDK_INT", sdkInt.toString())
        props.setIfBaseKey(baseKeys, "Build.VERSION.RELEASE", androidRelease)
        props.setIfBaseKey(baseKeys, "Platforms", cleanAbis.joinToString(","))
        props.setIfBaseKey(baseKeys, "Screen.Density", densityDpi.toString())
        props.setIfBaseKey(baseKeys, "Screen.Width", widthPx.toString())
        props.setIfBaseKey(baseKeys, "Screen.Height", heightPx.toString())

        props.setIfBaseKey(baseKeys, "Build.FINGERPRINT", fingerprint)
        props.setIfBaseKey(baseKeys, "Build.DEVICE", device)
        props.setIfBaseKey(baseKeys, "Build.PRODUCT", product)
        props.setIfBaseKey(baseKeys, "Build.BRAND", brand)
        props.setIfBaseKey(baseKeys, "Build.HARDWARE", hardware)
        props.setIfBaseKey(baseKeys, "Build.ID", buildId)
        props.setIfBaseKey(baseKeys, "Build.BOOTLOADER", bootloader)
        props.setIfBaseKey(baseKeys, "Build.RADIO", radio)

        features
            ?.map { it.trim() }
            ?.filter { it.isNotEmpty() }
            ?.takeIf { it.isNotEmpty() }
            ?.let { props.setIfBaseKey(baseKeys, "Features", it.joinToString(",")) }

        sharedLibraries
            ?.map { it.trim() }
            ?.filter { it.isNotEmpty() }
            ?.takeIf { it.isNotEmpty() }
            ?.let { props.setIfBaseKey(baseKeys, "SharedLibraries", it.joinToString(",")) }

        if (glVersion != null && glVersion > 0) {
            props.setIfBaseKey(baseKeys, "GL.Version", glVersion.toString())
        }

        return DeviceRegistry.parse(id, props)
    }

    fun profileFromJson(
        profileJson: JSONObject,
        id: String = "${profileJson.getString("manufacturer")}_${profileJson.getString("model")}"
            .replace(Regex("[^a-zA-Z0-9._-]"), "_")
    ): PlayDeviceProfile {
        val props = DeviceRegistry.default.toProperties()
        val baseKeys = props.stringPropertyNames()
        val overridden = mutableListOf<String>()

        val manufacturer = profileJson.getString("manufacturer")
        val model = profileJson.getString("model")
        if ("UserReadableName" in baseKeys) {
            props.setProperty("UserReadableName", "$manufacturer $model")
            overridden += "UserReadableName"
        }

        STRING_KEY_MAP.forEach { (jsonKey, propKey) ->
            if (propKey in baseKeys && profileJson.has(jsonKey)) {
                val value = profileJson.optString(jsonKey, "").trim()
                if (value.isNotEmpty()) {
                    props.setProperty(propKey, value)
                    overridden += propKey
                }
            }
        }

        INT_KEY_MAP.forEach { (jsonKey, propKey) ->
            if (propKey in baseKeys && profileJson.has(jsonKey) && !profileJson.isNull(jsonKey)) {
                val value = profileJson.getInt(jsonKey)
                if (jsonKey != "glVersion" || value > 0) {
                    props.setProperty(propKey, value.toString())
                    overridden += propKey
                }
            }
        }

        LIST_KEY_MAP.forEach { (jsonKey, propKey) ->
            if (propKey in baseKeys && profileJson.has(jsonKey) && !profileJson.isNull(jsonKey)) {
                val array = profileJson.getJSONArray(jsonKey)
                val items = List(array.length()) { index -> array.optString(index, "").trim() }
                    .filter { it.isNotEmpty() }
                if (jsonKey == "abis") {
                    require(items.isNotEmpty()) { "La lista de ABIs no puede estar vacía" }
                }
                if (items.isNotEmpty()) {
                    props.setProperty(propKey, items.joinToString(","))
                    overridden += propKey
                }
            }
        }

        val remainingBaseKeys = baseKeys - overridden.toSet()
        Log.d(TAG, "profileFromJson -> overridden=${overridden.sorted()}")
        Log.d(TAG, "profileFromJson -> inheritedFromBase=${remainingBaseKeys.sorted()}")

        return DeviceRegistry.parse(id, props)
    }

    private fun Properties.setIfBaseKey(baseKeys: Set<String>, key: String, value: String?) {
        if (key in baseKeys && !value.isNullOrBlank()) {
            setProperty(key, value.trim())
        }
    }

    fun createAnonymousClient(
        profile: PlayDeviceProfile,
        locale: Locale = Locale.getDefault(),
        httpClient: OkHttpClient = DohHttpClient.sharedClient
    ): PlayClient {
        Log.d(
            TAG,
            "createAnonymousClient -> id=${profile.id}, " +
                "model=${profile.property("Build.MANUFACTURER")} ${profile.property("Build.MODEL")}, " +
                "brand=${profile.property("Build.BRAND")}, " +
                "device=${profile.property("Build.DEVICE")}, " +
                "product=${profile.property("Build.PRODUCT")}, " +
                "hardware=${profile.property("Build.HARDWARE")}, " +
                "buildId=${profile.property("Build.ID")}, " +
                "bootloader=${profile.property("Build.BOOTLOADER")}, " +
                "radio=${profile.property("Build.RADIO")}, " +
                "sdk=${profile.property("Build.VERSION.SDK_INT")}, " +
                "release=${profile.property("Build.VERSION.RELEASE")}, " +
                "Platforms=${profile.property("Platforms")}, " +
                "density=${profile.property("Screen.Density")}, " +
                "screen=${profile.property("Screen.Width")}x${profile.property("Screen.Height")}, " +
                "glVersion=${profile.property("GL.Version")}, " +
                "buildFingerprint=${profile.property("Build.FINGERPRINT")}"
        )
        val engine = OkHttpEngine(httpClient)
        val sessions = DefaultPlaySessions(
            engine = engine,
            device = profile,
            locale = locale
        )
        return PlayClient(engine = engine, sessions = sessions)
    }

    fun createAnonymousClient(
        profileProvider: () -> PlayDeviceProfile,
        localeProvider: () -> Locale = { Locale.getDefault() },
        httpClient: OkHttpClient = DohHttpClient.sharedClient
    ): PlayClient {
        val engine = OkHttpEngine(httpClient)
        val sessions = DefaultPlaySessions(
            engine = engine,
            device = profileProvider,
            locale = localeProvider
        )
        return PlayClient(engine = engine, sessions = sessions)
    }
}
