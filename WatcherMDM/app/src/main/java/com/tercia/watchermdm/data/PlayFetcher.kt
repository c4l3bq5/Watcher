package com.tercia.watchermdm.data

import com.aurora.gplayapi.PlayClient
import com.aurora.gplayapi.model.App
import com.aurora.gplayapi.model.AppFile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.IOException

class PlayFetcher(
    private val playClient: PlayClient,
    private val downloadDir: File,
    private val httpClient: OkHttpClient = DohHttpClient.sharedClient
) {

    suspend fun getAppDetails(packageName: String): App {
        return playClient.apps.details(packageName)
    }

    suspend fun listDeliveryFiles(app: App): List<AppFile> = withContext(Dispatchers.IO) {
        val delivery = playClient.delivery
            .resolveDelivery(app.packageName, app.versionCode, app.offerType)

        delivery.files.filter {
            it.type == AppFile.Type.BASE || it.type == AppFile.Type.SPLIT
        }
    }

    suspend fun downloadApp(app: App): List<File> = withContext(Dispatchers.IO) {
        val delivery = playClient.delivery
            .resolveDelivery(app.packageName, app.versionCode, app.offerType)

        if (!downloadDir.exists()) {
            downloadDir.mkdirs()
        }

        val cookieHeader = delivery.downloadAuthCookies
            .takeIf { it.isNotEmpty() }
            ?.joinToString("; ") { "${it.name}=${it.value}" }

        val apkFiles = delivery.files.filter {
            it.type == AppFile.Type.BASE || it.type == AppFile.Type.SPLIT
        }

        apkFiles.mapIndexed { index, appFile ->
            val fileName = appFile.name.ifBlank { "${app.packageName}_$index.apk" }
            val target = File(downloadDir, fileName)

            val requestBuilder = Request.Builder().url(appFile.url)
            if (!cookieHeader.isNullOrBlank()) {
                requestBuilder.header("Cookie", cookieHeader)
            }

            httpClient.newCall(requestBuilder.build()).execute().use { response ->
                if (!response.isSuccessful) {
                    throw IOException("Failed to download $fileName: HTTP ${response.code}")
                }
                response.body.byteStream().use { input ->
                    target.outputStream().use { output ->
                        input.copyTo(output)
                    }
                }
            }
            target
        }
    }
}