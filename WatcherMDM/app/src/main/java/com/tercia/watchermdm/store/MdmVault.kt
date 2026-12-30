package com.tercia.watchermdm.store

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class MdmVault(context: Context) {

    private val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    var serverUrl: String?
        get() = decrypt(KEY_SERVER_URL)
        set(value) = encryptOrRemove(KEY_SERVER_URL, value?.trimEnd('/'))

    var deviceId: String?
        get() = decrypt(KEY_DEVICE_ID)
        set(value) = encryptOrRemove(KEY_DEVICE_ID, value)

    var groupId: String?
        get() = decrypt(KEY_GROUP_ID)
        set(value) = encryptOrRemove(KEY_GROUP_ID, value)

    var deviceToken: String?
        get() = decrypt(KEY_DEVICE_TOKEN)
        set(value) = encryptOrRemove(KEY_DEVICE_TOKEN, value)

    var pendingProvisioningServerUrl: String?
        get() = decrypt(KEY_PENDING_PROV_SERVER_URL)
        set(value) = encryptOrRemove(KEY_PENDING_PROV_SERVER_URL, value?.trim()?.trimEnd('/'))

    var pendingProvisioningToken: String?
        get() = decrypt(KEY_PENDING_PROV_TOKEN)
        set(value) = encryptOrRemove(KEY_PENDING_PROV_TOKEN, value?.trim())

    val isEnrolled: Boolean
        get() = !serverUrl.isNullOrBlank() && !deviceToken.isNullOrBlank()

    /** ID estable de respaldo cuando el equipo aún no es Device Owner o el OEM oculta Build.getSerial(). */
    fun getOrCreateFallbackHardwareId(): String {
        val existing = decrypt(KEY_FALLBACK_HW_ID)
        if (!existing.isNullOrBlank()) return existing
        val generated = "fallback-${UUID.randomUUID()}"
        encryptOrRemove(KEY_FALLBACK_HW_ID, generated)
        return generated
    }

    fun clearEnrollment() {
        prefs.edit()
            .remove(KEY_DEVICE_ID)
            .remove(KEY_GROUP_ID)
            .remove(KEY_DEVICE_TOKEN)
            .apply()
    }

    fun clearPendingProvisioning() {
        prefs.edit()
            .remove(KEY_PENDING_PROV_SERVER_URL)
            .remove(KEY_PENDING_PROV_TOKEN)
            .apply()
    }

    private fun getOrCreateKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (ks.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }

        val keyGen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        val spec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        keyGen.init(spec)
        return keyGen.generateKey()
    }

    private fun encryptOrRemove(key: String, plain: String?) {
        if (plain == null) {
            prefs.edit().remove(key).apply()
            return
        }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        val iv = cipher.iv
        val ciphertext = cipher.doFinal(plain.toByteArray(Charsets.UTF_8))
        val payload = ByteArray(1 + iv.size + ciphertext.size)
        payload[0] = iv.size.toByte()
        System.arraycopy(iv, 0, payload, 1, iv.size)
        System.arraycopy(ciphertext, 0, payload, 1 + iv.size, ciphertext.size)
        val encoded = Base64.encodeToString(payload, Base64.NO_WRAP)
        prefs.edit().putString(key, encoded).apply()
    }

    private fun decrypt(key: String): String? {
        val encoded = prefs.getString(key, null) ?: return null
        return try {
            val payload = Base64.decode(encoded, Base64.NO_WRAP)
            val ivLen = payload[0].toInt() and 0xFF
            val iv = payload.copyOfRange(1, 1 + ivLen)
            val ciphertext = payload.copyOfRange(1 + ivLen, payload.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(128, iv))
            String(cipher.doFinal(ciphertext), Charsets.UTF_8)
        } catch (_: Exception) {
            null
        }
    }

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS = "watcher_mdm_vault_aes_key"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val PREFS_NAME = "watcher_mdm_vault"
        private const val KEY_SERVER_URL = "server_url"
        private const val KEY_DEVICE_ID = "device_id"
        private const val KEY_GROUP_ID = "group_id"
        private const val KEY_DEVICE_TOKEN = "device_token"
        private const val KEY_FALLBACK_HW_ID = "fallback_hw_id"
        private const val KEY_PENDING_PROV_SERVER_URL = "pending_prov_server_url"
        private const val KEY_PENDING_PROV_TOKEN = "pending_prov_token"
    }
}