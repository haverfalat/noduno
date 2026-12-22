package hu.oxf.noduno.agent

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.media.projection.MediaProjectionManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.PowerManager
import android.provider.Settings
import android.view.ViewGroup
import android.widget.*
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import kotlinx.coroutines.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject

class MainActivity : AppCompatActivity() {

    private lateinit var serverInput: EditText
    private lateinit var tokenInput: EditText
    private lateinit var statusText: TextView
    private lateinit var permSummary: TextView

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val http = OkHttpClient()

    private val runtimePermLauncher = registerForActivityResult(
        ActivityResultContracts.RequestMultiplePermissions()
    ) { refreshStatus() }

    private val screenCaptureLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { res ->
        if (res.resultCode == Activity.RESULT_OK && res.data != null) {
            NodunoPrefs.mediaProjectionResultCode = res.resultCode
            NodunoPrefs.mediaProjectionData = res.data
            startAgentService()
        }
        refreshStatus()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val scroll = ScrollView(this).apply {
            setBackgroundColor(Color.parseColor("#0B0F17"))
        }
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(48, 48, 48, 48)
        }
        scroll.addView(root, ViewGroup.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
        ))

        val title = TextView(this).apply {
            text = "Noduno Agent"
            textSize = 22f
            setTextColor(Color.WHITE)
        }
        statusText = TextView(this).apply {
            textSize = 14f
            setTextColor(Color.parseColor("#94A3B8"))
            setPadding(0, 8, 0, 24)
        }
        permSummary = TextView(this).apply {
            textSize = 13f
            setTextColor(Color.parseColor("#CBD5E1"))
            setPadding(0, 16, 0, 24)
        }

        serverInput = EditText(this).apply {
            hint = "Server URL (e.g. https://noduno.example.com)"
            setText(NodunoPrefs.server(this@MainActivity))
            setTextColor(Color.WHITE)
            setHintTextColor(Color.GRAY)
            isFocusable = true
        }
        tokenInput = EditText(this).apply {
            hint = "Bootstrap / Enrollment Token"
            setText(NodunoPrefs.token(this@MainActivity))
            setTextColor(Color.WHITE)
            setHintTextColor(Color.GRAY)
            isFocusable = true
        }

        val btnEnroll = makeButton("1. Enroll & Start Agent Service") { enrollAndStart() }
        val btnAllPerms = makeButton("2. Request Runtime Permissions (Cam/Mic/GPS/Notif)") { requestAllRuntimePermissions() }
        val btnBattery = makeButton("3. Disable Battery Optimization (Keep Alive)") { requestBatteryExemption() }
        val btnOverlay = makeButton("4. Allow Display Over Other Apps (Screen Lock)") { requestOverlayPermission() }
        val btnFiles = makeButton("5. Allow All Files Access") { requestAllFilesPermission() }
        val btnAccess = makeButton("6. Enable Accessibility (Remote Input & Input Lock)") {
            if (NodunoAccessibilityService.instance != null) {
                statusText.text = "Accessibility Service is already enabled."
                Toast.makeText(this, "Accessibility Service already active", Toast.LENGTH_SHORT).show()
            } else {
                try {
                    startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
                } catch (_: Throwable) {
                    openAppSettingsFallback("Open Accessibility in TV Settings.")
                }
            }
        }
        val btnAdmin = makeButton("7. Enable Device Admin (OS Lock)") { requestDeviceAdmin() }
        val btnScreen = makeButton("8. Grant Screen Capture (MediaProjection)") { requestScreenCapture() }
        val btnUpdate = makeButton("9. Check for Agent Update (v${BuildConfig.VERSION_NAME})") {
            statusText.text = "Checking for updates..."
            scope.launch(Dispatchers.IO) {
                val msg = try {
                    checkForAndroidUpdateStatic(this@MainActivity, http, force = true)
                } catch (t: Throwable) {
                    "Update check failed: ${t.message}"
                }
                withContext(Dispatchers.Main) {
                    statusText.text = msg
                    Toast.makeText(this@MainActivity, msg, Toast.LENGTH_LONG).show()
                }
            }
        }

        root.addView(title)
        root.addView(statusText)
        root.addView(serverInput)
        root.addView(tokenInput)
        root.addView(btnEnroll)
        root.addView(permSummary)
        root.addView(btnAllPerms)
        root.addView(btnBattery)
        root.addView(btnOverlay)
        root.addView(btnFiles)
        root.addView(btnAccess)
        root.addView(btnAdmin)
        root.addView(btnScreen)
        root.addView(btnUpdate)

        setContentView(scroll)
        refreshStatus()
        if (NodunoPrefs.token(this).isNotBlank()) {
            startAgentService()
        } else {
            val embSrv = NodunoPrefs.server(this)
            val embTok = NodunoPrefs.embeddedBootstrapToken(this)
            if (embSrv.isNotBlank() && embTok.isNotBlank()) {
                serverInput.setText(embSrv)
                tokenInput.setText(embTok)
                enrollAndStart()
            }
        }
    }

    override fun onResume() {
        super.onResume()
        refreshStatus()
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    private fun makeButton(label: String, onClick: () -> Unit): Button =
        Button(this).apply {
            text = label
            isFocusable = true
            isFocusableInTouchMode = false
            val lp = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT
            ).apply { setMargins(0, 8, 0, 8) }
            layoutParams = lp
            setOnClickListener { onClick() }
        }

    private fun requestAllRuntimePermissions() {
        val perms = mutableListOf(
            Manifest.permission.CAMERA,
            Manifest.permission.RECORD_AUDIO,
            Manifest.permission.ACCESS_FINE_LOCATION,
            Manifest.permission.ACCESS_COARSE_LOCATION
        )
        if (Build.VERSION.SDK_INT >= 33) {
            perms.add(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (Build.VERSION.SDK_INT <= 32) {
            perms.add(Manifest.permission.READ_EXTERNAL_STORAGE)
            perms.add(Manifest.permission.WRITE_EXTERNAL_STORAGE)
        }
        runtimePermLauncher.launch(perms.toTypedArray())
    }

    private fun requestBatteryExemption() {
        val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
        if (pm.isIgnoringBatteryOptimizations(packageName)) {
            statusText.text = "Battery optimization is already disabled."
            Toast.makeText(this, "Battery optimization already disabled", Toast.LENGTH_SHORT).show()
            return
        }
        try {
            val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
                data = Uri.parse("package:$packageName")
            }
            startActivity(intent)
        } catch (_: Throwable) {
            openAppSettingsFallback("Open Battery / App settings to disable optimization.")
        }
    }

    private fun requestOverlayPermission() {
        if (Settings.canDrawOverlays(this)) {
            statusText.text = "Display Over Other Apps is already allowed."
            Toast.makeText(this, "Overlay permission already granted", Toast.LENGTH_SHORT).show()
            return
        }
        try {
            startActivity(Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse("package:$packageName")))
        } catch (_: Throwable) {
            openAppSettingsFallback("Open App permissions to allow Display Over Other Apps.")
        }
    }

    private fun requestAllFilesPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R || Environment.isExternalStorageManager()) {
            statusText.text = "All Files Access is already allowed."
            Toast.makeText(this, "All Files Access already granted", Toast.LENGTH_SHORT).show()
            return
        }
        try {
            startActivity(Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, Uri.parse("package:$packageName")))
        } catch (_: Throwable) {
            openAppSettingsFallback("Open App permissions to grant Files access.")
        }
    }

    private fun openAppSettingsFallback(msg: String) {
        statusText.text = msg
        Toast.makeText(this, msg, Toast.LENGTH_LONG).show()
        try {
            startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
        } catch (_: Throwable) {
            try { startActivity(Intent(Settings.ACTION_SETTINGS)) } catch (_: Throwable) {}
        }
    }

    private fun requestDeviceAdmin() {
        val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)
        val intent = Intent(DevicePolicyManager.ACTION_ADD_DEVICE_ADMIN).apply {
            putExtra(DevicePolicyManager.EXTRA_DEVICE_ADMIN, comp)
            putExtra(DevicePolicyManager.EXTRA_ADD_EXPLANATION, "Required to lock screen and enforce classroom policies.")
        }
        startActivity(intent)
    }

    private fun requestScreenCapture() {
        val mpm = getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
        screenCaptureLauncher.launch(mpm.createScreenCaptureIntent())
    }

    private fun enrollAndStart() {
        val srv = serverInput.text.toString().trim().trimEnd('/')
        val tok = tokenInput.text.toString().trim()
        if (srv.isBlank() || tok.isBlank()) {
            statusText.text = "Enter Server URL and Enrollment/Agent Token."
            return
        }
        NodunoPrefs.setServer(this, srv)
        statusText.text = "Enrolling with $srv…"
        scope.launch(Dispatchers.IO) {
            try {
                val am = getSystemService(Context.ACTIVITY_SERVICE) as android.app.ActivityManager
                val mi = android.app.ActivityManager.MemoryInfo()
                am.getMemoryInfo(mi)
                val rawAbi = Build.SUPPORTED_ABIS.firstOrNull() ?: "arm64"
                val goArch = if (rawAbi.contains("x86_64")) "amd64" else "arm64"
                val payload = JSONObject().apply {
                    put("UID", NodunoPrefs.uid(this@MainActivity))
                    put("Host", "${Build.MANUFACTURER} ${Build.MODEL}")
                    put("OS", "android")
                    put("Arch", goArch)
                    put("CPUs", Runtime.getRuntime().availableProcessors())
                    put("Memory", mi.totalMem)
                    put("Username", "android")
                    put("Version", BuildConfig.VERSION_NAME)
                }
                val req = Request.Builder()
                    .url("$srv/enroll")
                    .header("Authorization", "Bearer $tok")
                    .post(payload.toString().toRequestBody("application/json".toMediaType()))
                    .build()
                var errMsg: String? = null
                http.newCall(req).execute().use { res ->
                    val rawBody = res.body?.string() ?: "{}"
                    if (res.isSuccessful) {
                        val trimmed = rawBody.trim()
                        val agentTok = if (trimmed.startsWith("\"")) {
                            org.json.JSONTokener(trimmed).nextValue()?.toString() ?: ""
                        } else if (trimmed.startsWith("{")) {
                            val body = JSONObject(trimmed)
                            body.optString("Token").ifBlank { body.optString("token") }
                        } else {
                            trimmed
                        }
                        if (agentTok.isNotBlank()) {
                            NodunoPrefs.setToken(this@MainActivity, agentTok)
                        } else {
                            errMsg = "Enroll succeeded but returned no Token"
                        }
                    } else {
                        errMsg = "Enroll failed (HTTP ${res.code}): $rawBody"
                    }
                }
                withContext(Dispatchers.Main) {
                    if (errMsg != null) {
                        statusText.text = errMsg
                    } else {
                        startAgentService()
                        refreshStatus()
                    }
                }
            } catch (t: Throwable) {
                withContext(Dispatchers.Main) {
                    statusText.text = "Enrollment error: ${t.message}"
                }
            }
        }
    }

    private fun startAgentService() {
        val svc = Intent(this, NodunoAgentService::class.java)
        ContextCompat.startForegroundService(this, svc)
    }

    private fun refreshStatus() {
        val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
        val dpm = getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
        val comp = ComponentName(this, NodunoDeviceAdminReceiver::class.java)

        val cam = ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        val mic = ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        val gps = ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
        val bat = pm.isIgnoringBatteryOptimizations(packageName)
        val ovl = Settings.canDrawOverlays(this)
        val files = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) Environment.isExternalStorageManager() else true
        val acc = NodunoAccessibilityService.instance != null
        val adm = dpm.isAdminActive(comp)
        val scr = NodunoPrefs.mediaProjectionData != null

        fun yn(b: Boolean) = if (b) "OK" else "Missing"
        statusText.text = when {
            NodunoPrefs.token(this).isBlank() -> "Not enrolled yet (v${BuildConfig.VERSION_NAME})"
            NodunoAgentService.presenceOnline -> "Online · Connected (v${BuildConfig.VERSION_NAME})"
            NodunoAgentService.lastConnError.isNotBlank() -> "Enrolled · Reconnecting: ${NodunoAgentService.lastConnError}"
            else -> "Enrolled · Connecting… (v${BuildConfig.VERSION_NAME})"
        }
        permSummary.text = """
            Camera: ${yn(cam)}  |  Mic: ${yn(mic)}  |  GPS: ${yn(gps)}
            Battery Exempt: ${yn(bat)}  |  Overlay: ${yn(ovl)}  |  Files: ${yn(files)}
            Accessibility: ${yn(acc)}  |  Device Admin: ${yn(adm)}  |  Screen: ${yn(scr)}
        """.trimIndent()
    }
}
