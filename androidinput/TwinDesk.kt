package dev.mygo

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PixelFormat
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.util.DisplayMetrics
import android.os.Bundle
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import org.json.JSONObject
import org.json.JSONArray

// 仅在本机开启接收并完成配对后显示光标。无障碍事件本身不被采集。
class TwinDeskService : AccessibilityService() {
    companion object { var current: TwinDeskService? = null }
    private val wm by lazy { getSystemService(WINDOW_SERVICE) as WindowManager }
    // 整屏只创建一个不可触摸的透明覆盖层；移动时仅重绘圆点，避免每帧重新布局窗口。
    private val params = WindowManager.LayoutParams(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.MATCH_PARENT,
        WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
        WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN,
        PixelFormat.TRANSLUCENT).apply {
        gravity = Gravity.TOP or Gravity.LEFT
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            // Android 15+ 默认让应用窗口避开系统栏；注入坐标却是整块显示屏的绝对像素。
            // 覆盖层必须与手势坐标共用屏幕原点，否则光标和点击会整体产生状态栏高度偏移。
            setFitInsetsTypes(0)
            setFitInsetsSides(0)
            layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
        }
    }
    private var cursor: CursorOverlay? = null
    private var drag: Pair<Float,Float>? = null
    override fun onServiceConnected() { current = this }
    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}
    override fun onInterrupt() { hide() }
    override fun onDestroy() { hide(); current = null; super.onDestroy() }
    fun hide() {
        cursor?.let { wm.removeView(it) }
        cursor = null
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
                var view = cursor
                if (view == null) {
                    view = CursorOverlay(this)
                    cursor = view
                    wm.addView(view, params)
                }
                view.moveTo(x, y)
            }
            "down" -> drag = x to y
            "up" -> { drag?.let { gesture(it.first,it.second,x,y) }; drag = null }
            "scroll" -> {
                val metrics = DisplayMetrics()
                wm.defaultDisplay.getRealMetrics(metrics)
                val h = metrics.heightPixels.toFloat()
                gesture(x,y,x,(y+a.getInt("delta")).coerceIn(1f,h-1))
            }
            "back" -> performGlobalAction(GLOBAL_ACTION_BACK)
            "text" -> edit(a.getString("text"),false)
            "erase" -> edit("",true)
            "hide" -> hide()
        }
    }
}

// 圆点在整屏覆盖层的 Canvas 上重绘，不触发 WindowManager 的逐帧窗口重新布局。
private class CursorOverlay(context: Context) : View(context) {
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = 0xff17ddbd.toInt()
    }
    private val outline = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xff001122.toInt() }
    private val radius = 8f * resources.displayMetrics.density
    private var cursorX = 0f
    private var cursorY = 0f
    private var hasPosition = false

    fun moveTo(x: Float, y: Float) {
        val pad = (radius + 2f).toInt() + 1
        val left = kotlin.math.floor((if (hasPosition) minOf(cursorX, x) else x) - pad).toInt()
        val top = kotlin.math.floor((if (hasPosition) minOf(cursorY, y) else y) - pad).toInt()
        val right = kotlin.math.ceil((if (hasPosition) maxOf(cursorX, x) else x) + pad).toInt()
        val bottom = kotlin.math.ceil((if (hasPosition) maxOf(cursorY, y) else y) + pad).toInt()
        cursorX = x
        cursorY = y
        hasPosition = true
        invalidate(left, top, right, bottom)
    }
    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        canvas.drawCircle(cursorX, cursorY, radius + 2f, outline)
        canvas.drawCircle(cursorX, cursorY, radius, paint)
    }
}

class TwinDeskPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val context = PluginHost.context
        val service = TwinDeskService.current
        val wm = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val metrics = DisplayMetrics().also { wm.defaultDisplay.getRealMetrics(it) }
        when (method) {
            "info" -> {
                val tv = (context.resources.configuration.uiMode and Configuration.UI_MODE_TYPE_MASK) == Configuration.UI_MODE_TYPE_TELEVISION
                val connectivity = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
                // 手机可能同时连着 Wi-Fi 和移动网络；优先返回 Wi-Fi 地址，避免把运营商内网 IP
                // 展示成局域网连接地址。读取 LinkProperties 不需要位置权限或扫描 Wi-Fi。
                val addressCandidates = connectivity.allNetworks.flatMap { network ->
                    val isWifi = connectivity.getNetworkCapabilities(network)?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
                    connectivity.getLinkProperties(network)?.linkAddresses.orEmpty().mapNotNull { link ->
                        val address = link.address
                        if (address is java.net.Inet4Address && address.isSiteLocalAddress) isWifi to address.hostAddress else null
                    }
                }
                val wifiAddresses = addressCandidates.filter { it.first }.map { it.second }.distinct()
                val addresses = wifiAddresses.ifEmpty { addressCandidates.map { it.second }.distinct() }
                val ipArray = JSONArray()
                addresses.forEach { ipArray.put(it) }
                reply.success(JSONObject().put("enabled", service != null).put("tv", tv)
                    .put("width",metrics.widthPixels).put("height",metrics.heightPixels).put("ips", ipArray)
                    .put("dir",context.filesDir.absolutePath))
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
