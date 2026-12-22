package com.tercia.watchermdm

import android.content.pm.PackageManager
import android.os.Bundle
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.lifecycleScope
import com.tercia.watchermdm.admin.PolicyManager
import com.tercia.watchermdm.data.DeviceProfile
import com.tercia.watchermdm.data.PlayClientFactory
import com.tercia.watchermdm.data.PlayFetcher
import com.tercia.watchermdm.install.SilentInstaller
import com.tercia.watchermdm.ui.theme.WatcherMDMTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import com.tercia.watchermdm.data.DohHttpClient
import java.io.File

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        getExternalFilesDir(null)
        super.onCreate(savedInstanceState)
        val policy = PolicyManager(this)
        setContent {
            WatcherMDMTheme {
                Column(
                    Modifier
                        .systemBarsPadding()
                        .verticalScroll(rememberScrollState())
                        .padding(24.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Text(if (policy.isOwner()) "Device Owner: SÍ" else "Device Owner: NO")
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
                Log.d(
                    TAG,
                    "[$packageName] Iniciando flujo (dryRun=$dryRun)"
                )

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

    private companion object {
        const val TAG = "WatcherPlayUpdate"
    }
}