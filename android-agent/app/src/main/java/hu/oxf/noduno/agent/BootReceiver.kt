package hu.oxf.noduno.agent

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.UserManager
import androidx.core.content.ContextCompat

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (context.getSystemService(UserManager::class.java)?.isUserUnlocked != true) return
        if (NodunoPrefs.token(context).isNotBlank()) {
            val svc = Intent(context, NodunoAgentService::class.java)
            ContextCompat.startForegroundService(context, svc)
        }
    }
}
