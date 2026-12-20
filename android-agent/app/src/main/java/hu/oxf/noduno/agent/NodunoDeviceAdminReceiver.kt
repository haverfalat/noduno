package hu.oxf.noduno.agent

import android.app.admin.DeviceAdminReceiver
import android.content.Context
import android.content.Intent

class NodunoDeviceAdminReceiver : DeviceAdminReceiver() {
    override fun onEnabled(context: Context, intent: Intent) {
        super.onEnabled(context, intent)
    }
}
