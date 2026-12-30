package com.tercia.watchermdm.provisioning

import android.Manifest
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.Parcelable
import android.os.PersistableBundle
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.store.MdmVault

data class ProvisioningCredentials(
    val serverUrl: String,
    val enrollmentToken: String
) {
    val isValid: Boolean
        get() = serverUrl.isNotBlank() && enrollmentToken.isNotBlank()
}

object ProvisioningExtras {

    fun extractFromIntent(intent: Intent?): ProvisioningCredentials? {
        if (intent == null) return null

        val persistable = extractPersistableBundle(intent)
        if (persistable != null) {
            val url = (persistable.getString("serverUrl")
                ?: persistable.getString("server_url"))
                .orEmpty().trim().trimEnd('/')
            val token = (persistable.getString("enrollmentToken")
                ?: persistable.getString("enrollment_token"))
                .orEmpty().trim()
            if (url.isNotBlank() || token.isNotBlank()) {
                return ProvisioningCredentials(url, token)
            }
        }

        val bundle = extractBundle(intent)
        if (bundle != null) {
            val url = (bundle.getString("serverUrl")
                ?: bundle.getString("server_url"))
                .orEmpty().trim().trimEnd('/')
            val token = (bundle.getString("enrollmentToken")
                ?: bundle.getString("enrollment_token"))
                .orEmpty().trim()
            if (url.isNotBlank() || token.isNotBlank()) {
                return ProvisioningCredentials(url, token)
            }
        }

        return null
    }

    fun captureFromIntent(context: Context, intent: Intent?): ProvisioningCredentials? {
        val creds = extractFromIntent(intent) ?: return null
        val vault = MdmVault(context)
        if (creds.serverUrl.isNotBlank()) {
            vault.pendingProvisioningServerUrl = creds.serverUrl
        }
        if (creds.enrollmentToken.isNotBlank()) {
            vault.pendingProvisioningToken = creds.enrollmentToken
        }
        return creds
    }

    fun resolve(context: Context, intent: Intent?): ProvisioningCredentials {
        captureFromIntent(context, intent)
        val vault = MdmVault(context)
        return ProvisioningCredentials(
            serverUrl = vault.pendingProvisioningServerUrl.orEmpty().trim().trimEnd('/'),
            enrollmentToken = vault.pendingProvisioningToken.orEmpty().trim()
        )
    }

    fun clear(context: Context) {
        MdmVault(context).clearPendingProvisioning()
    }

    fun grantReadPhoneStateIfOwner(context: Context) {
        runCatching {
            val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
            val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)
            if (dpm.isDeviceOwnerApp(context.packageName)) {
                dpm.setPermissionGrantState(
                    admin,
                    context.packageName,
                    Manifest.permission.READ_PHONE_STATE,
                    DevicePolicyManager.PERMISSION_GRANT_STATE_GRANTED
                )
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun extractPersistableBundle(intent: Intent): PersistableBundle? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            runCatching {
                intent.getParcelableExtra(
                    DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE,
                    PersistableBundle::class.java
                )
            }.getOrNull()
        } else {
            intent.getParcelableExtra<Parcelable>(
                DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE
            ) as? PersistableBundle
        }
    }

    @Suppress("DEPRECATION")
    private fun extractBundle(intent: Intent): Bundle? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            runCatching {
                intent.getParcelableExtra(
                    DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE,
                    Bundle::class.java
                )
            }.getOrNull()
        } else {
            intent.getParcelableExtra<Parcelable>(
                DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE
            ) as? Bundle
        }
    }
}
