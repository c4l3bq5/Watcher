package com.tercia.watchermdm

import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.lifecycleScope
import com.tercia.watchermdm.admin.PolicyManager
import com.tercia.watchermdm.data.DeviceProfile
import com.tercia.watchermdm.data.DohHttpClient
import com.tercia.watchermdm.data.PlayClientFactory
import com.tercia.watchermdm.data.PlayFetcher
import com.tercia.watchermdm.install.SilentInstaller
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import com.tercia.watchermdm.sync.MdmSyncEngine
import com.tercia.watchermdm.sync.MdmSyncService
import com.tercia.watchermdm.ui.theme.WatcherMDMTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import androidx.compose.foundation.layout.Row
import androidx.compose.material3.OutlinedCard
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.text.font.FontWeight
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import com.tercia.watchermdm.links.CorporateLinksConfig
import com.tercia.watchermdm.links.CorporateLinksManager
import com.tercia.watchermdm.links.PinShortcutResult
import org.json.JSONObject

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        getExternalFilesDir(null)
        super.onCreate(savedInstanceState)

        val policy = PolicyManager(this)
        val vault = MdmVault(this)
        val localState = LocalStateStore(this)
        val syncEngine = MdmSyncEngine(this)

        // Si el equipo ya estaba enrolado, asegura que el servicio de latido esté activo
        if (vault.isEnrolled) {
            MdmSyncService.start(this, syncNow = false)
        }

        setContent {
            var serverUrl by remember {
                mutableStateOf(vault.serverUrl ?: "http://127.0.0.1:8000")
            }
            var enrollmentToken by remember { mutableStateOf("") }
            var isEnrolled by remember { mutableStateOf(vault.isEnrolled) }
            var deviceId by remember { mutableStateOf(vault.deviceId.orEmpty()) }
            var appliedHash by remember { mutableStateOf(localState.appliedPolicyHash) }
            var busy by remember { mutableStateOf(false) }
            var statusMsg by remember {
                mutableStateOf(if (vault.isEnrolled) "Enrolado y listo" else "Sin enrolar")
            }

            var linksConfig by remember { mutableStateOf(loadCorporateLinks(localState)) }

            DisposableEffect(Unit) {
                val observer = LifecycleEventObserver { _, event ->
                    if (event == Lifecycle.Event.ON_RESUME) {
                        appliedHash = localState.appliedPolicyHash
                        linksConfig = loadCorporateLinks(localState)
                    }
                }
                this@MainActivity.lifecycle.addObserver(observer)
                onDispose { this@MainActivity.lifecycle.removeObserver(observer) }
            }

            WatcherMDMTheme {
                Column(
                    Modifier
                        .systemBarsPadding()
                        .verticalScroll(rememberScrollState())
                        .padding(24.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Text(if (policy.isOwner()) "Device Owner: SÍ" else "Device Owner: NO")
                    Text("Estado MDM: $statusMsg")
                    if (isEnrolled) {
                        Text("Device ID: $deviceId")
                        Text("Policy Hash: ${appliedHash.take(12).ifBlank { "(pendiente)" }}")
                    }

                    OutlinedTextField(
                        value = serverUrl,
                        onValueChange = { serverUrl = it },
                        label = { Text("Server URL") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )

                    if (!isEnrolled) {
                        OutlinedTextField(
                            value = enrollmentToken,
                            onValueChange = { enrollmentToken = it },
                            label = { Text("Enrollment Token") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth()
                        )
                        Button(
                            enabled = !busy && serverUrl.isNotBlank() && enrollmentToken.isNotBlank(),
                            onClick = {
                                busy = true
                                statusMsg = "Enrolando..."
                                lifecycleScope.launch(Dispatchers.IO) {
                                    val res = syncEngine.enroll(serverUrl, enrollmentToken)
                                    withContext(Dispatchers.Main) {
                                        busy = false
                                        res.onSuccess { newId ->
                                            isEnrolled = true
                                            deviceId = newId
                                            appliedHash = localState.appliedPolicyHash
                                            linksConfig = loadCorporateLinks(localState)
                                            enrollmentToken = ""
                                            statusMsg = "Enrolado OK -> iniciando check-in"
                                            MdmSyncService.start(this@MainActivity, syncNow = true)
                                        }.onFailure { err ->
                                            statusMsg = "Error enrolando: ${err.message}"
                                        }
                                    }
                                }
                            }
                        ) { Text("Enrolar dispositivo") }
                    } else {
                        Button(
                            enabled = !busy,
                            onClick = {
                                busy = true
                                statusMsg = "Ejecutando check-in..."
                                lifecycleScope.launch(Dispatchers.IO) {
                                    val res = syncEngine.runCheckin()
                                    withContext(Dispatchers.Main) {
                                        busy = false
                                        res.onSuccess { interval ->
                                            appliedHash = localState.appliedPolicyHash
                                            statusMsg = "Check-in OK (próximo en ${interval}s)"
                                            statusMsg = "Check-in OK (próximo en ${interval}s)"
                                            MdmSyncService.start(this@MainActivity, syncNow = false)
                                        }.onFailure { err ->
                                            statusMsg = "Error check-in: ${err.message}"
                                        }
                                    }
                                }
                            }
                        ) { Text("Check-in ahora") }

                        OutlinedButton(
                            enabled = !busy,
                            onClick = {
                                stopService(Intent(this@MainActivity, MdmSyncService::class.java))
                                vault.clearEnrollment()
                                localState.appliedPolicyHash = ""
                                localState.lastSentAppsHash = ""
                                localState.corporateLinksJson = "{}"
                                isEnrolled = false
                                deviceId = ""
                                appliedHash = ""
                                linksConfig = CorporateLinksManager.parseFromPolicy(null)
                                statusMsg = "Enrolamiento local limpiado"
                            }
                        ) { Text("Limpiar enrolamiento local (pruebas)") }
                    }

                    if (isEnrolled) {
                        HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))
                        Text(
                            text = "Accesos corporativos (${linksConfig.folderName})",
                            fontWeight = FontWeight.SemiBold
                        )
                        if (linksConfig.items.isEmpty()) {
                            Text("Sin enlaces configurados en la política del grupo.")
                        } else {
                            linksConfig.items.forEach { link ->
                                OutlinedCard(modifier = Modifier.fillMaxWidth()) {
                                    Column(
                                        modifier = Modifier.padding(12.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp)
                                    ) {
                                        Text(text = link.name, fontWeight = FontWeight.Medium)
                                        Text(text = link.url)
                                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                            Button(
                                                onClick = {
                                                    val opened = CorporateLinksManager.openLink(this@MainActivity, link.url)
                                                    if (!opened) {
                                                        statusMsg = "No se pudo abrir ${link.name}"
                                                    }
                                                }
                                            ) { Text("Abrir") }
                                            OutlinedButton(
                                                onClick = {
                                                    statusMsg = when (
                                                        val res = CorporateLinksManager.requestPinShortcut(this@MainActivity, link)
                                                    ) {
                                                        PinShortcutResult.Requested -> "Acceso directo enviado: ${link.name}"
                                                        PinShortcutResult.NotSupported -> "El launcher no soporta fijar accesos directos"
                                                        is PinShortcutResult.Failed -> "Error fijando ${link.name}: ${res.reason}"
                                                    }
                                                }
                                            ) { Text("Fijar en inicio") }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))

                    Button(onClick = { policy.lock() }) { Text("Bloquear pantalla") }
                    Button(onClick = { policy.setCameraDisabled(true) }) { Text("Deshabilitar cámara") }
                    Button(onClick = { policy.setCameraDisabled(false) }) { Text("Habilitar cámara") }
                    Button(onClick = { policy.releaseOwner() }) { Text("Liberar Device Owner") }
                    Button(onClick = {
                        val f = File(getExternalFilesDir(null), "appCentrix.apk")
                        SilentInstaller(this@MainActivity).install(listOf(f))
                    }) { Text("Instalar APK de prueba") }
                    Button(onClick = {
                        val profile = DeviceProfile.collect(this@MainActivity)
                        Log.d("WatcherProfile", profile.toString(2))
                    }) { Text("Ver perfil del dispositivo") }
                    Button(onClick = {
                        updateFromPlay("com.whatsapp")
                    }) { Text("Actualizar WhatsApp") }
                    Button(onClick = {
                        updateFromPlay("com.whatsapp", dryRun = true)
                    }) { Text("Listar APKs WhatsApp") }
                    Button(onClick = {
                        updateFromPlay("com.azure.authenticator")
                    }) { Text("Actualizar Authenticator") }
                    Button(onClick = {
                        updateFromPlay("com.azure.authenticator", dryRun = true)
                    }) { Text("Listar APKs Authenticator") }
                    Button(onClick = { policy.hidePlayStore(true) }) { Text("Ocultar Play Store") }
                    Button(onClick = { policy.hidePlayStore(false) }) { Text("Restaurar Play Store") }
                }
            }
        }
    }

    private fun getInstalledVersionCode(packageName: String): Long? {
        return try {
            val info = packageManager.getPackageInfo(packageName, 0)
            PackageInfoCompat.getLongVersionCode(info)
        } catch (_: PackageManager.NameNotFoundException) {
            null
        }
    }

    private fun updateFromPlay(packageName: String, dryRun: Boolean = false) {
        lifecycleScope.launch(Dispatchers.IO) {
            try {
                Log.d(TAG, "[$packageName] Iniciando flujo (dryRun=$dryRun)")

                val profileJson = DeviceProfile.collect(this@MainActivity)
                Log.d(TAG, "[$packageName] ABIs reales: ${profileJson.getJSONArray("abis")}")

                val playProfile = PlayClientFactory.profileFromJson(profileJson)
                val httpClient = DohHttpClient.sharedClient
                val playClient = PlayClientFactory.createAnonymousClient(
                    profile = playProfile,
                    httpClient = httpClient
                )
                val downloadDir = File(cacheDir, "apks/$packageName")
                val fetcher = PlayFetcher(playClient, downloadDir, httpClient)

                Log.d(
                    TAG,
                    "[$packageName] Sesión anónima lista | Perfil=$playProfile | Platforms=${playProfile.property("Platforms")}"
                )

                val app = fetcher.getAppDetails(packageName)
                val installedVersionCode = getInstalledVersionCode(packageName)
                Log.d(
                    TAG,
                    "[$packageName] Detalles: ${app.displayName} v${app.versionName} | Play=${app.versionCode} | Instalado=${installedVersionCode ?: "no instalado"}"
                )

                if (dryRun) {
                    val files = fetcher.listDeliveryFiles(app)
                    Log.d(TAG, "[$packageName] Dry-run: ${files.size} archivos disponibles en Play:")
                    files.forEach { file ->
                        Log.d(TAG, "[$packageName]   - ${file.name} (${file.type}, ${file.size} bytes)")
                    }
                    return@launch
                }

                if (installedVersionCode != null && app.versionCode <= installedVersionCode) {
                    Log.d(
                        TAG,
                        "[$packageName] Omitiendo descarga: versión instalada ($installedVersionCode) >= Play (${app.versionCode})"
                    )
                    return@launch
                }

                val apks = fetcher.downloadApp(app)
                Log.d(TAG, "[$packageName] APKs descargados: ${apks.map { it.name }}")

                SilentInstaller(this@MainActivity).install(apks, packageName)
                Log.d(TAG, "[$packageName] Sesión de instalación enviada")
            } catch (e: Exception) {
                Log.e(TAG, "[$packageName] Error: ${e.message}", e)
            }
        }
    }

    private fun loadCorporateLinks(localState: LocalStateStore): CorporateLinksConfig {
        return try {
            val section = JSONObject(localState.corporateLinksJson)
            CorporateLinksManager.parseFromPolicy(JSONObject().put("corporateLinks", section))
        } catch (_: Exception) {
            CorporateLinksManager.parseFromPolicy(null)
        }
    }

    private companion object {
        const val TAG = "WatcherPlayUpdate"
    }
}