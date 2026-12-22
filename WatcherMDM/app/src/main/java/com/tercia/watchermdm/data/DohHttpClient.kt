package com.tercia.watchermdm.data

import android.util.Log
import okhttp3.Dns
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.dnsoverhttps.DnsOverHttps
import java.net.InetAddress
import java.net.UnknownHostException
import java.util.concurrent.TimeUnit

object DohHttpClient {

    private const val TAG = "WatcherDohDns"

    private val bootstrapClient: OkHttpClient by lazy {
        OkHttpClient.Builder()
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(10, TimeUnit.SECONDS)
            .build()
    }

    private val googleDoh: DnsOverHttps by lazy {
        DnsOverHttps.Builder()
            .client(bootstrapClient)
            .url("https://dns.google/dns-query".toHttpUrl())
            .bootstrapDnsHosts(
                InetAddress.getByName("8.8.8.8"),
                InetAddress.getByName("8.8.4.4")
            )
            .includeIPv6(false) // Evita rutas IPv6 en redes Wi-Fi solo IPv4
            .build()
    }

    private val cloudflareDoh: DnsOverHttps by lazy {
        DnsOverHttps.Builder()
            .client(bootstrapClient)
            .url("https://1.1.1.1/dns-query".toHttpUrl())
            .bootstrapDnsHosts(
                InetAddress.getByName("1.1.1.1"),
                InetAddress.getByName("1.0.0.1")
            )
            .includeIPv6(false)
            .build()
    }

    private val fallbackDns = object : Dns {
        override fun lookup(hostname: String): List<InetAddress> {
            // 1. Intentar Google DoH (puerto 443)
            try {
                val res = googleDoh.lookup(hostname)
                if (res.isNotEmpty()) {
                    Log.d(TAG, "DoH Google -> $hostname = ${res.map { it.hostAddress }}")
                    return res
                }
            } catch (e: Exception) {
                Log.w(TAG, "DoH Google falló para $hostname: ${e.message}")
            }

            // 2. Intentar Cloudflare DoH (respaldo)
            try {
                val res = cloudflareDoh.lookup(hostname)
                if (res.isNotEmpty()) {
                    Log.d(TAG, "DoH Cloudflare -> $hostname = ${res.map { it.hostAddress }}")
                    return res
                }
            } catch (e: Exception) {
                Log.w(TAG, "DoH Cloudflare falló para $hostname: ${e.message}")
            }

            // 3. Fallback al DNS del sistema
            Log.d(TAG, "Fallback a Dns.SYSTEM para $hostname")
            return try {
                Dns.SYSTEM.lookup(hostname)
            } catch (e: UnknownHostException) {
                throw e
            }
        }
    }

    val sharedClient: OkHttpClient by lazy {
        OkHttpClient.Builder()
            .dns(fallbackDns)
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(60, TimeUnit.SECONDS)
            .writeTimeout(30, TimeUnit.SECONDS)
            .build()
    }
}