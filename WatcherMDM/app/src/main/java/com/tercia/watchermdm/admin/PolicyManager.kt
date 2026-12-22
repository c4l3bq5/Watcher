package com.tercia.watchermdm.admin

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context

class PolicyManager(private val context: Context) {
    private val dpm = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
    private val admin = ComponentName(context, MdmDeviceAdminReceiver::class.java)

    fun isOwner() = dpm.isDeviceOwnerApp(context.packageName)
    fun lock() = dpm.lockNow()
    fun setCameraDisabled(disabled: Boolean) = dpm.setCameraDisabled(admin, disabled)
    fun releaseOwner() = dpm.clearDeviceOwnerApp(context.packageName)
    fun hidePlayStore(hide: Boolean) {
        dpm.setApplicationHidden(admin, "com.android.vending", hide)
    }
}