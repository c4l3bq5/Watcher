package com.tercia.watchermdm.provisioning

import android.Manifest
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.PersistableBundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.tercia.watchermdm.admin.MdmDeviceAdminReceiver
import com.tercia.watchermdm.sync.MdmSyncEngine
import com.tercia.watchermdm.sync.MdmSyncService
import com.tercia.watchermdm.ui.theme.WatcherMDMTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

class AdminPolicyComplianceActivity : ComponentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val extras = extractAdminExtras()
        val serverUrl = extras?.getString("serverUrl").orEmpty().trim()
        val enrollmentToken = extras?.getString("enrollmentToken").orEmpty().trim()

        // Auto-concede READ_PHONE_STATE como Device Owner para leer Build.getSerial()
        grantSerialPermissionIfOwner()

        setContent {
            var status by remember { mutableStateOf("Enrolando equipo en Watcher MDM...") }
            var busy by remember { mutableStateOf(true) }
            var retryTrigger by remember { mutableIntStateOf(0) }

            LaunchedEffect(retryTrigger) {
                if (serverUrl.isBlank() || enrollmentToken.isBlank()) {
                    busy = false
                    status = "El QR no incluyó serverUrl o enrollmentToken. Puedes continuar y enrolar manualmente."
                    return@LaunchedEffect
                }

                busy = true
                status = "Conectando con $serverUrl..."
                val res = withContext(Dispatchers.IO) {
                    MdmSyncEngine(applicationContext).enroll(serverUrl, enrollmentToken)
                }

                res.onSuccess {
                    MdmSyncService.start(applicationContext, syncNow = true)
                    setResult(RESULT_OK)
                    finish()
                }.onFailure { err ->
                    busy = false
                    status = "Error al enrolar: ${err.message}"
                }
            }

            WatcherMDMTheme {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(24.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    if (busy) {
                        CircularProgressIndicator()
                    }
                    Text(status)
                    if (!busy) {
                        if (serverUrl.isNotBlank() && enrollmentToken.isNotBlank()) {
                            Button(onClick = { retryTrigger++ }) {
                                Text("Reintentar enrolamiento")
                            }
                        }
                        OutlinedButton(onClick = {
                            // Mantiene el Device Owner activo aunque el enrolamiento se haga luego
                            setResult(RESULT_OK)
                            finish()
                        }) {
                            Text("Continuar sin enrolar")
                        }
                    }
                }
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun extractAdminExtras(): PersistableBundle? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            intent.getParcelableExtra(
                DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE,
                PersistableBundle::class.java
            )
        } else {
            intent.getParcelableExtra(DevicePolicyManager.EXTRA_PROVISIONING_ADMIN_EXTRAS_BUNDLE)
        }
    }

    private fun grantSerialPermissionIfOwner() {
        runCatching {
            val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
            val admin = ComponentName(this, MdmDeviceAdminReceiver::class.java)
            if (dpm.isDeviceOwnerApp(packageName)) {
                dpm.setPermissionGrantState(
                    admin,
                    packageName,
                    Manifest.permission.READ_PHONE_STATE,
                    DevicePolicyManager.PERMISSION_GRANT_STATE_GRANTED
                )
            }
        }
    }
}