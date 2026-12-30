package com.tercia.watchermdm

import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.lifecycleScope
import com.tercia.watchermdm.admin.PolicyManager
import com.tercia.watchermdm.data.DeviceProfile
import com.tercia.watchermdm.data.DohHttpClient
import com.tercia.watchermdm.data.PlayClientFactory
import com.tercia.watchermdm.data.PlayFetcher
import com.tercia.watchermdm.install.SilentInstaller
import com.tercia.watchermdm.launcher.LauncherDataSource
import com.tercia.watchermdm.store.LocalStateStore
import com.tercia.watchermdm.store.MdmVault
import com.tercia.watchermdm.sync.MdmSyncEngine
import com.tercia.watchermdm.sync.MdmSyncService
import com.tercia.watchermdm.ui.theme.WatcherMDMTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Request
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

data class ManagedAppUi(
    val packageName: String,
    val title: String,
    val source: String,
    val policy: String,
    val url: String,
    val sha256: String,
    val isInstalled: Boolean
)

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val policyManager = PolicyManager(this)
        val vault = MdmVault(this)
        val localState = LocalStateStore(this)
        val syncEngine = MdmSyncEngine(this)
        val dataSource = LauncherDataSource(this)

        if (vault.isEnrolled) {
            MdmSyncService.start(this, syncNow = false)
        }

        setContent {
            var isEnrolled by remember { mutableStateOf(vault.isEnrolled) }
            var showSupportEnroll by remember { mutableStateOf(false) }
            var titleTapCount by remember { mutableIntStateOf(0) }
            var lastTitleTapMs by remember { mutableLongStateOf(0L) }

            var serverUrl by remember { mutableStateOf(vault.serverUrl ?: "") }
            var enrollmentToken by remember { mutableStateOf("") }
            var enrollBusy by remember { mutableStateOf(false) }
            var enrollError by remember { mutableStateOf<String?>(null) }

            var syncBusy by remember { mutableStateOf(false) }
            var syncFeedback by remember { mutableStateOf<String?>(null) }
            var managedApps by remember { mutableStateOf(loadManagedApps(this, localState)) }
            var lastSyncMs by remember { mutableStateOf(localState.lastCheckinEpochMs) }
            var appliedHash by remember { mutableStateOf(localState.appliedPolicyHash) }
            var sysState by remember { mutableStateOf(dataSource.readSystemState()) }
            val installingState = remember { mutableStateMapOf<String, Boolean>() }

            DisposableEffect(Unit) {
                val observer = LifecycleEventObserver { _, event ->
                    if (event == Lifecycle.Event.ON_RESUME) {
                        isEnrolled = vault.isEnrolled
                        managedApps = loadManagedApps(this@MainActivity, localState)
                        lastSyncMs = localState.lastCheckinEpochMs
                        appliedHash = localState.appliedPolicyHash
                        sysState = dataSource.readSystemState()
                    }
                }
                lifecycle.addObserver(observer)
                onDispose { lifecycle.removeObserver(observer) }
            }

            WatcherMDMTheme {
                Scaffold { innerPadding ->
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .padding(innerPadding)
                            .systemBarsPadding()
                            .verticalScroll(rememberScrollState())
                            .padding(horizontal = 20.dp, vertical = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(16.dp)
                    ) {
                        Text(
                            text = "WatcherMDM",
                            style = MaterialTheme.typography.headlineSmall,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier.clickable(
                                interactionSource = remember { MutableInteractionSource() },
                                indication = null
                            ) {
                                if (!isEnrolled) {
                                    val now = System.currentTimeMillis()
                                    titleTapCount = if (now - lastTitleTapMs <= 2500L) {
                                        titleTapCount + 1
                                    } else {
                                        1
                                    }
                                    lastTitleTapMs = now
                                    if (titleTapCount >= 7) {
                                        showSupportEnroll = !showSupportEnroll
                                        titleTapCount = 0
                                    }
                                }
                            }
                        )

                        if (!isEnrolled) {
                            Card(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.padding(16.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Text(
                                        text = "Dispositivo pendiente de aprovisionamiento corporativo",
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.SemiBold
                                    )
                                    Text(
                                        text = "Este equipo aún no está vinculado a la organización. Escanea el código QR corporativo durante la configuración inicial.",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant
                                    )
                                }
                            }

                            if (showSupportEnroll) {
                                Card(modifier = Modifier.fillMaxWidth()) {
                                    Column(
                                        modifier = Modifier.padding(16.dp),
                                        verticalArrangement = Arrangement.spacedBy(12.dp)
                                    ) {
                                        Text(
                                            text = "Acceso de soporte (laboratorio)",
                                            style = MaterialTheme.typography.titleSmall,
                                            fontWeight = FontWeight.SemiBold
                                        )
                                        OutlinedTextField(
                                            value = serverUrl,
                                            onValueChange = { serverUrl = it },
                                            label = { Text("URL del servidor") },
                                            singleLine = true,
                                            modifier = Modifier.fillMaxWidth()
                                        )
                                        OutlinedTextField(
                                            value = enrollmentToken,
                                            onValueChange = { enrollmentToken = it },
                                            label = { Text("Token de enrolamiento") },
                                            singleLine = true,
                                            modifier = Modifier.fillMaxWidth()
                                        )
                                        enrollError?.let {
                                            Text(
                                                text = it,
                                                color = MaterialTheme.colorScheme.error,
                                                style = MaterialTheme.typography.bodySmall
                                            )
                                        }
                                        Button(
                                            enabled = !enrollBusy && serverUrl.isNotBlank() && enrollmentToken.isNotBlank(),
                                            modifier = Modifier.fillMaxWidth(),
                                            onClick = {
                                                enrollBusy = true
                                                enrollError = null
                                                lifecycleScope.launch(Dispatchers.IO) {
                                                    val res = syncEngine.enroll(serverUrl, enrollmentToken)
                                                    withContext(Dispatchers.Main) {
                                                        enrollBusy = false
                                                        res.onSuccess {
                                                            isEnrolled = true
                                                            showSupportEnroll = false
                                                            enrollmentToken = ""
                                                            managedApps = loadManagedApps(this@MainActivity, localState)
                                                            lastSyncMs = localState.lastCheckinEpochMs
                                                            appliedHash = localState.appliedPolicyHash
                                                            MdmSyncService.start(this@MainActivity, syncNow = true)
                                                        }.onFailure { err ->
                                                            enrollError = err.message ?: "Error al enrolar"
                                                        }
                                                    }
                                                }
                                            }
                                        ) {
                                            Text(if (enrollBusy) "Enrolando..." else "Enrolar dispositivo")
                                        }
                                    }
                                }
                            }
                        } else {
                            // 1) Información del dispositivo
                            Card(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.padding(16.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Text(
                                            text = "Información del dispositivo",
                                            style = MaterialTheme.typography.titleMedium,
                                            fontWeight = FontWeight.SemiBold
                                        )
                                        TextButton(
                                            enabled = !syncBusy,
                                            onClick = {
                                                syncBusy = true
                                                syncFeedback = null
                                                lifecycleScope.launch(Dispatchers.IO) {
                                                    val res = syncEngine.runCheckin()
                                                    val refreshedApps = loadManagedApps(this@MainActivity, localState)
                                                    withContext(Dispatchers.Main) {
                                                        syncBusy = false
                                                        managedApps = refreshedApps
                                                        lastSyncMs = localState.lastCheckinEpochMs
                                                        appliedHash = localState.appliedPolicyHash
                                                        sysState = dataSource.readSystemState()
                                                        syncFeedback = if (res.isSuccess) {
                                                            "Sincronizado"
                                                        } else {
                                                            "No se pudo sincronizar"
                                                        }
                                                    }
                                                }
                                            }
                                        ) {
                                            Text(if (syncBusy) "Sincronizando..." else "Sincronizar")
                                        }
                                    }

                                    DeviceInfoRow(
                                        "Modelo / fabricante",
                                        "${Build.MANUFACTURER} ${Build.MODEL}".trim()
                                    )
                                    DeviceInfoRow(
                                        "Hardware ID / serial",
                                        resolveDisplayHardwareId(policyManager, vault)
                                    )
                                    DeviceInfoRow(
                                        "Versión WatcherMDM",
                                        currentAppVersion(this@MainActivity)
                                    )
                                    DeviceInfoRow(
                                        "Conexión / última sync",
                                        "${sysState.network.label} · ${formatSyncTime(lastSyncMs)}"
                                    )
                                    DeviceInfoRow(
                                        "Estado de política",
                                        if (appliedHash.isNotBlank()) {
                                            "Aplicada (${appliedHash.take(8)})"
                                        } else {
                                            "Pendiente"
                                        }
                                    )

                                    syncFeedback?.let {
                                        Text(
                                            text = it,
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.primary
                                        )
                                    }
                                }
                            }

                            // 2) Listado de apps gestionadas / catálogo asignado
                            Card(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.padding(16.dp),
                                    verticalArrangement = Arrangement.spacedBy(12.dp)
                                ) {
                                    Text(
                                        text = "Aplicaciones gestionadas",
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.SemiBold
                                    )
                                    if (managedApps.isEmpty()) {
                                        Text(
                                            text = "No hay aplicaciones asignadas a este dispositivo.",
                                            style = MaterialTheme.typography.bodyMedium,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant
                                        )
                                    } else {
                                        managedApps.forEachIndexed { idx, app ->
                                            if (idx > 0) HorizontalDivider()
                                            val isInstalling = installingState[app.packageName] == true
                                            val launchIntent = remember(app.packageName, app.isInstalled) {
                                                if (app.isInstalled) {
                                                    packageManager.getLaunchIntentForPackage(app.packageName)
                                                } else {
                                                    null
                                                }
                                            }
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                horizontalArrangement = Arrangement.SpaceBetween,
                                                verticalAlignment = Alignment.CenterVertically
                                            ) {
                                                Column(
                                                    modifier = Modifier
                                                        .weight(1f)
                                                        .padding(end = 8.dp)
                                                ) {
                                                    Text(
                                                        text = app.title.ifBlank { app.packageName },
                                                        style = MaterialTheme.typography.bodyLarge,
                                                        fontWeight = FontWeight.Medium
                                                    )
                                                    Text(
                                                        text = when {
                                                            isInstalling -> "Instalando..."
                                                            app.isInstalled -> "Instalada"
                                                            else -> "Disponible"
                                                        },
                                                        style = MaterialTheme.typography.bodySmall,
                                                        color = MaterialTheme.colorScheme.onSurfaceVariant
                                                    )
                                                }
                                                OutlinedButton(
                                                    enabled = !isInstalling && (!app.isInstalled || launchIntent != null),
                                                    onClick = {
                                                        if (app.isInstalled && launchIntent != null) {
                                                            startActivity(launchIntent)
                                                        } else {
                                                            installingState[app.packageName] = true
                                                            lifecycleScope.launch(Dispatchers.IO) {
                                                                installManagedApp(this@MainActivity, vault, app)
                                                                val refreshed = loadManagedApps(this@MainActivity, localState)
                                                                withContext(Dispatchers.Main) {
                                                                    installingState[app.packageName] = false
                                                                    managedApps = refreshed
                                                                }
                                                            }
                                                        }
                                                    }
                                                ) {
                                                    Text(
                                                        when {
                                                            isInstalling -> "Instalando..."
                                                            app.isInstalled && launchIntent != null -> "Abrir"
                                                            app.isInstalled -> "Instalada"
                                                            else -> "Instalar"
                                                        }
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DeviceInfoRow(label: String, value: String) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant
        )
        Text(
            text = value,
            style = MaterialTheme.typography.bodySmall,
            fontWeight = FontWeight.Medium
        )
    }
}

@SuppressLint("MissingPermission", "HardwareIds")
private fun resolveDisplayHardwareId(policyManager: PolicyManager, vault: MdmVault): String {
    if (policyManager.isOwner() && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
        try {
            val serial = Build.getSerial()
            if (!serial.isNullOrBlank() && !serial.equals("unknown", ignoreCase = true)) {
                return serial
            }
        } catch (_: SecurityException) {
        }
    }
    return vault.getOrCreateFallbackHardwareId()
}

private fun loadManagedApps(context: Context, state: LocalStateStore): List<ManagedAppUi> {
    val pm = context.packageManager
    val out = mutableListOf<ManagedAppUi>()
    runCatching {
        val policy = JSONObject(state.lastPolicyJson)
        val arr = policy.optJSONArray("managedApps") ?: return out
        for (i in 0 until arr.length()) {
            val obj = arr.optJSONObject(i) ?: continue
            val pkg = obj.optString("packageName", "").trim()
            if (pkg.isEmpty()) continue
            val installed = runCatching {
                pm.getPackageInfo(pkg, 0)
                true
            }.getOrDefault(false)
            out.add(
                ManagedAppUi(
                    packageName = pkg,
                    title = obj.optString("title", pkg),
                    source = obj.optString("source", "custom_apk"),
                    policy = obj.optString("policy", "available"),
                    url = obj.optString("url", ""),
                    sha256 = obj.optString("sha256", ""),
                    isInstalled = installed
                )
            )
        }
    }
    return out
}

private suspend fun installManagedApp(context: Context, vault: MdmVault, app: ManagedAppUi) {
    val installer = SilentInstaller(context)
    runCatching {
        if (app.source == "play_store" || app.source == "gplay" || app.url.isBlank()) {
            val downloadDir = File(context.cacheDir, "self_service_${System.currentTimeMillis()}")
            try {
                val profileJson = DeviceProfile.collect(context)
                val playProfile = PlayClientFactory.profileFromJson(profileJson)
                val httpClient = DohHttpClient.sharedClient
                val playClient = PlayClientFactory.createAnonymousClient(profile = playProfile, httpClient = httpClient)
                val fetcher = PlayFetcher(playClient, downloadDir, httpClient)
                val details = fetcher.getAppDetails(app.packageName)
                val apks = fetcher.downloadApp(details)
                if (apks.isNotEmpty()) {
                    installer.installAndWait(apks, app.packageName)
                }
            } finally {
                downloadDir.deleteRecursively()
            }
        } else {
            val resolved = if (app.url.startsWith("/")) {
                "${vault.serverUrl?.trimEnd('/').orEmpty()}${app.url}"
            } else app.url
            val tmp = File.createTempFile("self_apk_", ".apk", context.cacheDir)
            try {
                val req = Request.Builder().url(resolved).get().build()
                DohHttpClient.sharedClient.newCall(req).execute().use { resp ->
                    if (resp.isSuccessful) {
                        resp.body?.byteStream()?.use { input ->
                            tmp.outputStream().use { output -> input.copyTo(output) }
                        }
                        installer.installAndWait(listOf(tmp), app.packageName)
                    }
                }
            } finally {
                tmp.delete()
            }
        }
    }
}

private fun currentAppVersion(context: Context): String {
    return runCatching {
        val info = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            context.packageManager.getPackageInfo(context.packageName, PackageManager.PackageInfoFlags.of(0))
        } else {
            @Suppress("DEPRECATION")
            context.packageManager.getPackageInfo(context.packageName, 0)
        }
        val code = PackageInfoCompat.getLongVersionCode(info)
        "${info.versionName ?: "1.0"} ($code)"
    }.getOrDefault("—")
}

private fun formatSyncTime(epochMs: Long): String {
    if (epochMs <= 0L) return "Sin registros"
    return SimpleDateFormat("dd/MM/yyyy HH:mm:ss", Locale.getDefault()).format(Date(epochMs))
}
