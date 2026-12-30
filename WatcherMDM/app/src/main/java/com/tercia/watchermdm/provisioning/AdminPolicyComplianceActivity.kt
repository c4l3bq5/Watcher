package com.tercia.watchermdm.provisioning

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.tercia.watchermdm.store.MdmVault
import com.tercia.watchermdm.sync.MdmSyncEngine
import com.tercia.watchermdm.sync.MdmSyncService
import com.tercia.watchermdm.ui.theme.WatcherMDMTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

class AdminPolicyComplianceActivity : ComponentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        // Auto-concede READ_PHONE_STATE como Device Owner antes de leer Build.getSerial()
        ProvisioningExtras.grantReadPhoneStateIfOwner(applicationContext)

        val creds = ProvisioningExtras.resolve(applicationContext, intent)

        if (MdmVault(applicationContext).isEnrolled) {
            ProvisioningExtras.clear(applicationContext)
            MdmSyncService.start(applicationContext, syncNow = true)
            setResult(RESULT_OK)
            finish()
            return
        }

        setContent {
            var errorMessage by remember { mutableStateOf<String?>(null) }
            var busy by remember { mutableStateOf(true) }
            var retryTrigger by remember { mutableIntStateOf(0) }

            LaunchedEffect(retryTrigger) {
                if (!creds.isValid) {
                    busy = false
                    errorMessage = "El código QR no incluyó los datos de aprovisionamiento requeridos."
                    return@LaunchedEffect
                }

                busy = true
                errorMessage = null

                val retryBackoffMs = longArrayOf(2_000L, 3_000L, 5_000L, 5_000L)
                val engine = MdmSyncEngine(applicationContext)
                var lastError: Throwable? = null

                for (attempt in 0..retryBackoffMs.size) {
                    val res = withContext(Dispatchers.IO) {
                        engine.enroll(creds.serverUrl, creds.enrollmentToken)
                    }
                    if (res.isSuccess) {
                        ProvisioningExtras.clear(applicationContext)
                        MdmSyncService.start(applicationContext, syncNow = true)
                        setResult(RESULT_OK)
                        finish()
                        return@LaunchedEffect
                    }
                    lastError = res.exceptionOrNull()
                    if (attempt < retryBackoffMs.size) {
                        delay(retryBackoffMs[attempt])
                    }
                }

                busy = false
                errorMessage = "No se pudo conectar con el servidor corporativo (${lastError?.message ?: "sin red"})."
            }

            WatcherMDMTheme {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(32.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    if (busy) {
                        CircularProgressIndicator()
                        Text(
                            text = "Configurando dispositivo…",
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Medium,
                            textAlign = TextAlign.Center
                        )
                    } else {
                        Text(
                            text = errorMessage ?: "No se pudo completar la configuración.",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.error,
                            textAlign = TextAlign.Center
                        )
                        if (creds.isValid) {
                            Button(onClick = { retryTrigger++ }) {
                                Text("Reintentar")
                            }
                        }
                    }
                }
            }
        }
    }
}
