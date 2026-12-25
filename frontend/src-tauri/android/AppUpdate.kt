package com.vpspanel.app

import android.app.Activity
import android.content.Intent
import android.webkit.JavascriptInterface
import android.webkit.WebView
import androidx.annotation.Keep
import androidx.core.content.FileProvider
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import kotlin.concurrent.thread
import org.json.JSONObject

/**
 * Downloads a new version and opens the system installer, which asks the user and
 * accepts only an APK signed with the same key as this app.
 */
@Keep
class AppUpdate(private val activity: Activity, private val webView: WebView) {
  @JavascriptInterface
  fun install(url: String, token: String) {
    thread {
      val error = try {
        open(download(url, token))
        ""
      } catch (e: Exception) {
        e.message ?: e.toString()
      }
      webView.post {
        webView.evaluateJavascript("window.dispatchEvent(new CustomEvent('app-update', {detail: ${JSONObject.quote(error)}}))", null)
      }
    }
  }

  private fun download(url: String, token: String): File {
    val file = File(activity.cacheDir, "update.apk")
    val connection = URL(url).openConnection() as HttpURLConnection
    connection.connectTimeout = 20_000
    connection.readTimeout = 60_000
    connection.instanceFollowRedirects = false // the token is meant for the panel only
    connection.setRequestProperty("Authorization", "Bearer $token")
    try {
      if (connection.responseCode != 200) throw IOException("Serwer zwrócił błąd ${connection.responseCode}.")
      connection.inputStream.use { from -> file.outputStream().use { from.copyTo(it) } }
    } finally {
      connection.disconnect()
    }
    // Another package name would be installed next to this app, without the signature check.
    val name = activity.packageManager.getPackageArchiveInfo(file.path, 0)?.packageName
    if (name != activity.packageName) throw IOException("Pobrany plik jest uszkodzony.")
    return file
  }

  private fun open(apk: File) {
    val uri = FileProvider.getUriForFile(activity, "${activity.packageName}.fileprovider", apk)
    activity.startActivity(
      Intent(Intent.ACTION_VIEW)
        .setDataAndType(uri, "application/vnd.android.package-archive")
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    )
  }
}
