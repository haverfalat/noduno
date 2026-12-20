package hu.oxf.noduno.agent

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.graphics.Path
import android.os.Build
import android.os.Bundle
import android.view.KeyEvent
import android.view.View
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo

class NodunoAccessibilityService : AccessibilityService() {

    companion object {
        @Volatile
        var instance: NodunoAccessibilityService? = null

        @Volatile
        var inputLocked: Boolean = false

        @Volatile
        var lastForegroundPkg: String = ""
    }

    override fun onServiceConnected() {
        super.onServiceConnected()
        instance = this
    }

    override fun onDestroy() {
        instance = null
        super.onDestroy()
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event?.eventType == AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED) {
            val pkg = event.packageName?.toString()?.trim() ?: ""
            if (pkg.isNotEmpty() && pkg != lastForegroundPkg) {
                lastForegroundPkg = pkg
                NodunoAgentService.enqueueEvent("device.window.focus", "device_activity", "info", pkg)
            }
        }
    }

    override fun onInterrupt() {}

    override fun onKeyEvent(event: KeyEvent?): Boolean {
        if (inputLocked) {
            return true
        }
        return super.onKeyEvent(event)
    }

    fun tap(x: Float, y: Float) {
        val path = Path().apply { moveTo(x, y) }
        val stroke = GestureDescription.StrokeDescription(path, 0, 50)
        dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
    }

    fun doubleTap(x: Float, y: Float) {
        val p1 = Path().apply { moveTo(x, y) }
        val p2 = Path().apply { moveTo(x, y) }
        val s1 = GestureDescription.StrokeDescription(p1, 0, 40)
        val s2 = GestureDescription.StrokeDescription(p2, 95, 40)
        dispatchGesture(GestureDescription.Builder().addStroke(s1).addStroke(s2).build(), null, null)
    }

    fun longPress(x: Float, y: Float, durationMs: Long = 550) {
        val path = Path().apply { moveTo(x, y) }
        val stroke = GestureDescription.StrokeDescription(path, 0, durationMs)
        dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
    }

    fun swipe(x1: Float, y1: Float, x2: Float, y2: Float, durationMs: Long = 220) {
        val path = Path().apply {
            moveTo(x1, y1)
            lineTo(x2, y2)
        }
        val stroke = GestureDescription.StrokeDescription(path, 0, durationMs)
        dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
    }

    private fun moveFocus(direction: Int) {
        val focused = findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: rootInActiveWindow ?: return
        val next = focused.focusSearch(direction)
        if (next != null) {
            next.performAction(AccessibilityNodeInfo.ACTION_FOCUS)
            next.performAction(AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS)
        }
    }

    fun injectKey(key: String) {
        when (key.lowercase()) {
            "backspace" -> {
                val focused = findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
                val cur = focused?.text?.toString()
                if (focused != null && !cur.isNullOrEmpty() && focused.isEditable) {
                    val args = Bundle().apply {
                        putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, cur.dropLast(1))
                    }
                    focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
                } else {
                    performGlobalAction(GLOBAL_ACTION_BACK)
                }
            }
            "escape", "esc", "back" -> performGlobalAction(GLOBAL_ACTION_BACK)
            "home", "super", "meta", "lwin" -> performGlobalAction(GLOBAL_ACTION_HOME)
            "tab", "recents" -> performGlobalAction(GLOBAL_ACTION_RECENTS)
            "notifications" -> performGlobalAction(GLOBAL_ACTION_NOTIFICATIONS)
            "lock", "power" -> {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    performGlobalAction(GLOBAL_ACTION_LOCK_SCREEN)
                }
            }
            "return", "enter", "kp_enter", " " -> {
                if (Build.VERSION.SDK_INT >= 33) {
                    performGlobalAction(GLOBAL_ACTION_DPAD_CENTER)
                } else {
                    val focused = findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
                        ?: findFocus(AccessibilityNodeInfo.FOCUS_ACCESSIBILITY)
                    focused?.performAction(AccessibilityNodeInfo.ACTION_CLICK)
                }
            }
            "arrowup", "up" -> {
                if (Build.VERSION.SDK_INT >= 33) performGlobalAction(GLOBAL_ACTION_DPAD_UP)
                else moveFocus(View.FOCUS_UP)
            }
            "arrowdown", "down" -> {
                if (Build.VERSION.SDK_INT >= 33) performGlobalAction(GLOBAL_ACTION_DPAD_DOWN)
                else moveFocus(View.FOCUS_DOWN)
            }
            "arrowleft", "left" -> {
                if (Build.VERSION.SDK_INT >= 33) performGlobalAction(GLOBAL_ACTION_DPAD_LEFT)
                else moveFocus(View.FOCUS_LEFT)
            }
            "arrowright", "right" -> {
                if (Build.VERSION.SDK_INT >= 33) performGlobalAction(GLOBAL_ACTION_DPAD_RIGHT)
                else moveFocus(View.FOCUS_RIGHT)
            }
        }
    }

    fun injectText(txt: String) {
        if (txt.isEmpty()) return
        val focused = findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: return
        val cur = focused.text?.toString() ?: ""
        val args = Bundle().apply {
            putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, cur + txt)
        }
        focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
    }
}
