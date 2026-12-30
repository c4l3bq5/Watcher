package com.tercia.watchermdm.admin

import android.app.admin.DeviceAdminReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.widget.Toast
import com.tercia.watchermdm.provisioning.AdminPolicyComplianceActivity
import com.tercia.watchermdm.provisioning.ProvisioningExtras
import com.tercia.watchermdm.store.MdmVault
import com.tercia.watchermdm.sync.MdmSyncService

class MdmDeviceAdminReceiver : DeviceAdminReceiver() {
    override fun onEnabled(context: Context, intent: Intent) {
        Toast.makeText(context, "WatcherMDM: Device Admin activado", Toast.LENGTH_SHORT).show()
    }

    override fun onProfileProvisioningComplete(context: Context, intent: Intent) {
        val appContext = context.applicationContext
        ProvisioningExtras.captureFromIntent(appContext, intent)
        ProvisioningExtras.grantReadPhoneStateIfOwner(appContext)

        if (MdmVault(appContext).isEnrolled) {
            ProvisioningExtras.clear(appContext)
            MdmSyncService.start(appContext, syncNow = true)
            return
        }

        // En Android < 12 el Setup Wizard no siempre lanza ADMIN_POLICY_COMPLIANCE.
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) {
            val complianceIntent = Intent(appContext, AdminPolicyComplianceActivity::class.java).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            appContext.startActivity(complianceIntent)
        }
    }

    override fun onDisabled(context: Context, intent: Intent) {
        Toast.makeText(context, "WatcherMDM: Device Admin desactivado", Toast.LENGTH_SHORT).show()
    }
}
