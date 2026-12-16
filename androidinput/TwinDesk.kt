package dev.mygo

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Intent
import android.content.res.Configuration
import android.graphics.Path
import android.graphics.PixelFormat
import android.os.Bundle
import android.provider.Settings
import android.view.Gravity
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.TextView
import org.json.JSONObject

// 仅在本机开启接收并完成配对后显示光标。无障碍事件本身不被采集。
class TwinDeskService : AccessibilityService() {
    companion object { var current: TwinDeskService? = null }
    private val wm by lazy { getSystemService(WINDOW_SERVICE) as WindowManager }
    private val params = WindowManager.LayoutParams(48, 48,
        WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
        WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN,
        PixelFormat.TRANSLUCENT).apply { gravity = Gravity.TOP or Gravity.LEFT }
    private var dot: TextView? = null
    private var drag: Pair<Float,Float>? = null
    override fun onServiceConnected() { current = this }
    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}
    override fun onInterrupt() { hide() }
    override fun onDestroy() { hide(); current = null; super.onDestroy() }
    fun hide() {
        dot?.let { wm.removeView(it) }
        dot = null
        drag = null
    }
    private fun gesture(x: Float, y: Float, endX: Float, endY: Float) {
        val path = Path().apply { moveTo(x,y); if (x != endX || y != endY) lineTo(endX,endY) }
        val duration = if (x == endX && y == endY) 55L else 260L
        dispatchGesture(GestureDescription.Builder().addStroke(GestureDescription.StrokeDescription(path,0,duration)).build(),null,null)
    }
    // 只对当前聚焦且非密码的编辑框执行本地文本编辑，不向主控机回传内容。
    private fun edit(text: String, backspace: Boolean) {
        val node = findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: return
        if (!node.isEditable || node.isPassword) return
        val value = node.text?.toString().orEmpty()
        val end = node.textSelectionEnd.takeIf { it in 0..value.length } ?: value.length
        var start = node.textSelectionStart.takeIf { it in 0..end } ?: end
        if (backspace && start == end && start > 0) start = value.offsetByCodePoints(start,-1)
        val replacement = value.replaceRange(start,end,text)
        val args = Bundle().apply { putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,replacement) }
        if (node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT,args)) {
            val pos = start + text.length
            node.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION,Bundle().apply {
                putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT,pos)
                putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT,pos)
            })
        }
    }
    fun input(a: JSONObject) {
        val x = a.getInt("x").toFloat()
        val y = a.getInt("y").toFloat()
        when (a.getString("op")) {
            "move" -> {
                params.x = x.toInt() - 24
                params.y = y.toInt() - 24
                val view = dot
                if (view == null) {
                    dot = TextView(this).apply {
                        text = "●"; textSize = 15f; gravity = Gravity.CENTER
                        setTextColor(0xff17ddbd.toInt()); setShadowLayer(4f,0f,0f,0xff001122.toInt())
                        wm.addView(this,params)
                    }
                } else wm.updateViewLayout(view,params)
            }
            "down" -> drag = x to y
            "up" -> { drag?.let { gesture(it.first,it.second,x,y) }; drag = null }
            "scroll" -> {
                val h = resources.displayMetrics.heightPixels.toFloat()
                gesture(x,y,x,(y+a.getInt("delta")).coerceIn(1f,h-1))
            }
            "back" -> performGlobalAction(GLOBAL_ACTION_BACK)
            "text" -> edit(a.getString("text"),false)
            "erase" -> edit("",true)
            "hide" -> hide()
        }
    }
}

class TwinDeskPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val context = PluginHost.context
        val service = TwinDeskService.current
        val metrics = context.resources.displayMetrics
        when (method) {
            "info" -> {
                val tv = (context.resources.configuration.uiMode and Configuration.UI_MODE_TYPE_MASK) == Configuration.UI_MODE_TYPE_TELEVISION
                reply.success(JSONObject().put("enabled", service != null).put("tv", tv)
                    .put("width",metrics.widthPixels).put("height",metrics.heightPixels).put("dir",context.filesDir.absolutePath))
            }
            "settings" -> {
                context.startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                reply.success(null)
            }
            "input" -> {
                if (service == null) { reply.failure(PluginFailure("ServiceDisabled")); return }
                try { service.input(args); reply.success(null) }
                catch (err: RuntimeException) { reply.failure(PluginFailure("InputFailed",err.message.orEmpty())) }
            }
            else -> reply.failure(PluginFailure("NoMethod",method))
        }
    }
}
