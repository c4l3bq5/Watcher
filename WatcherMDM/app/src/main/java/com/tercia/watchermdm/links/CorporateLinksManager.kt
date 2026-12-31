package com.tercia.watchermdm.links

import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.ShortcutInfo
import android.content.pm.ShortcutManager
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.util.Log
import com.tercia.watchermdm.R
import org.json.JSONArray
import org.json.JSONObject

data class CorporateLink(
    val id: String,
    val name: String,
    val url: String
)

data class CorporateLinksConfig(
    val folderName: String,
    val items: List<CorporateLink>
)

sealed class PinShortcutResult {
    data object Requested : PinShortcutResult()
    data object NotSupported : PinShortcutResult()
    data class Failed(val reason: String) : PinShortcutResult()
}

object CorporateLinksManager {
    private const val TAG = "WatcherCorpLinks"
    const val CHROME_PACKAGE = "com.android.chrome"
    const val DEFAULT_FOLDER_NAME = "Corporativos"

    fun parseFromPolicy(policy: JSONObject?): CorporateLinksConfig {
        val section = policy?.optJSONObject("corporateLinks")
            ?: return CorporateLinksConfig(DEFAULT_FOLDER_NAME, emptyList())

        val folderName = section.optString("folderName", DEFAULT_FOLDER_NAME)
            .trim()
            .ifEmpty { DEFAULT_FOLDER_NAME }

        val items = mutableListOf<CorporateLink>()
        val seenUrls = HashSet<String>()
        for (arrayKey in listOf("items", "bookmarks")) {
            val array = section.optJSONArray(arrayKey) ?: continue
            for (i in 0 until array.length()) {
                val obj = array.optJSONObject(i) ?: continue
                val name = obj.optString("name", "").trim()
                val url = obj.optString("url", "").trim()
                if (name.isEmpty() || !isValidHttpUrl(url)) continue
                if (!seenUrls.add(url.lowercase())) continue

                val rawId = obj.optString("id", "").trim()
                val id = rawId.ifEmpty { "corp_${Integer.toHexString(url.hashCode())}" }
                items.add(CorporateLink(id = id, name = name, url = url))
            }
        }
        return CorporateLinksConfig(folderName = folderName, items = items)
    }

    /**
     * Opción D: aplica ManagedBookmarks en Chrome de forma silenciosa.
     * Nota: setApplicationRestrictions reemplaza el Bundle completo de Chrome;
     * al sumar otras políticas de Chrome las combinaremos en baseRestrictions.
     */
    fun applyChromeBookmarks(
        context: Context,
        dpm: DevicePolicyManager,
        admin: ComponentName,
        config: CorporateLinksConfig,
        baseRestrictions: Bundle = Bundle()
    ): Boolean {
        if (!dpm.isDeviceOwnerApp(context.packageName)) {
            Log.w(TAG, "No es Device Owner; se omite ManagedBookmarks")
            return false
        }

        val merged = Bundle(baseRestrictions)
        if (config.items.isNotEmpty()) {
            val bookmarksArray = JSONArray().apply {
                put(JSONObject().put("toplevel_name", config.folderName))
                for (link in config.items) {
                    put(
                        JSONObject()
                            .put("name", link.name)
                            .put("url", link.url)
                    )
                }
            }
            merged.putString("ManagedBookmarks", bookmarksArray.toString())
        } else {
            merged.remove("ManagedBookmarks")
        }

        return runCatching {
            dpm.setApplicationRestrictions(admin, CHROME_PACKAGE, merged)
            Log.i(TAG, "ManagedBookmarks aplicado en Chrome (${config.items.size} enlaces)")
            true
        }.onFailure {
            Log.e(TAG, "Error aplicando ManagedBookmarks: ${it.message}")
        }.getOrDefault(false)
    }

    /**
     * Opción C: abre el enlace en Chrome (si está instalado) o en el navegador predeterminado.
     */
    fun openLink(context: Context, url: String): Boolean {
        if (!isValidHttpUrl(url)) return false
        return runCatching {
            context.startActivity(buildOpenIntent(context, url))
            true
        }.onFailure {
            Log.e(TAG, "No se pudo abrir $url: ${it.message}")
        }.getOrDefault(false)
    }

    /**
     * Botón opcional "Fijar en inicio": solicita al launcher crear el icono.
     * Según el launcher o fabricante, suele mostrar un diálogo de confirmación.
     */
    fun requestPinShortcut(context: Context, link: CorporateLink): PinShortcutResult {
        if (!isValidHttpUrl(link.url)) {
            return PinShortcutResult.Failed("invalid_url")
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            return PinShortcutResult.NotSupported
        }
        val shortcutManager = context.getSystemService(ShortcutManager::class.java)
            ?: return PinShortcutResult.NotSupported

        if (!shortcutManager.isRequestPinShortcutSupported) {
            return PinShortcutResult.NotSupported
        }

        return runCatching {
            val info = ShortcutInfo.Builder(context, link.id)
                .setShortLabel(link.name.take(25))
                .setLongLabel(link.name.take(50))
                .setIcon(Icon.createWithResource(context, R.mipmap.ic_launcher))
                .setIntent(buildOpenIntent(context, link.url))
                .build()

            val accepted = shortcutManager.requestPinShortcut(info, null)
            if (accepted) PinShortcutResult.Requested else PinShortcutResult.NotSupported
        }.getOrElse {
            PinShortcutResult.Failed(it.message ?: "pin_error")
        }
    }

    private fun buildOpenIntent(context: Context, url: String): Intent {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        intent.setPackage(CHROME_PACKAGE)
        if (intent.resolveActivity(context.packageManager) == null) {
            intent.setPackage(null)
        }
        return intent
    }

    private fun isValidHttpUrl(url: String): Boolean {
        return url.startsWith("https://", ignoreCase = true) ||
                url.startsWith("http://", ignoreCase = true)
    }
}