package hu.oxf.noduno.agent

import android.content.Context
import android.content.Intent
import java.util.UUID

object NodunoPrefs {
    private const val PREF = "noduno_agent_prefs"

    // Held in memory for the lifetime of the process once granted upfront.
    @Volatile
    var mediaProjectionResultCode: Int = 0
    @Volatile
    var mediaProjectionData: Intent? = null

    fun server(ctx: Context): String =
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .getString("server", "https://nd-b.0xf.hu") ?: "https://nd-b.0xf.hu"

    fun setServer(ctx: Context, url: String) {
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .edit().putString("server", url.trim().trimEnd('/')).apply()
    }

    fun token(ctx: Context): String =
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .getString("token", "") ?: ""

    fun setToken(ctx: Context, tok: String) {
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            .edit().putString("token", tok.trim()).apply()
    }

    fun uid(ctx: Context): String {
        val sp = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
        var u = sp.getString("uid", null)
        if (u.isNullOrBlank()) {
            u = UUID.randomUUID().toString().replace("-", "")
            sp.edit().putString("uid", u).apply()
        }
        return u
    }
}
