package hu.oxf.noduno.agent

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.content.ContextCompat

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (NodunoPrefs.token(context).isNotBlank()) {
            val svc = Intent(context, NodunoAgentService::class.java)
            ContextCompat.startForegroundService(context, svc)
        }
    }
}
