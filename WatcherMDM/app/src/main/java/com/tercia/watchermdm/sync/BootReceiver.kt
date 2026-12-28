package com.tercia.watchermdm.sync

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.tercia.watchermdm.store.MdmVault

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED && MdmVault(context).isEnrolled) {
            MdmSyncService.start(context, syncNow = true)
        }
    }
}