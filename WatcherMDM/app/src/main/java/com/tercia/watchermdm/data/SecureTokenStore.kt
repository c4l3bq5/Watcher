package com.tercia.watchermdm.data

import android.content.Context
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey

class SecureTokenStore(context: Context) {
    private val masterKey = MasterKey.Builder(context)
        .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
        .build()

    private val prefs = EncryptedSharedPreferences.create(
        context, "watcher_secure_prefs", masterKey,
        EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
        EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM
    )

    fun saveCredentials(email: String, aasToken: String) {
        prefs.edit().putString("email", email).putString("aas_token", aasToken).apply()
    }

    fun getEmail(): String? = prefs.getString("email", null)
    fun getAasToken(): String? = prefs.getString("aas_token", null)
}