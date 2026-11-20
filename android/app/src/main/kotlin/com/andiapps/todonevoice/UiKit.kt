package com.andiapps.todonevoice

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.text.InputType
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat

fun dp(context: Context, value: Int): Int = (value * context.resources.displayMetrics.density).toInt()
fun themedColor(context: Context, resId: Int): Int = ContextCompat.getColor(context, resId)

/**
 * A small hand-rolled UI kit (the same approach and look as the health-tracker app): soft rounded cards on a
 * tinted background, pill buttons, chips, one palette (res/values/colors.xml, dark variant in values-night).
 * No Material dependency; screens are built in code with plain Views.
 */
object Ui {
    private fun shape(color: Int, radiusPx: Float, stroke: Int? = null, strokePx: Int = 0) = GradientDrawable().apply {
        setColor(color)
        cornerRadius = radiusPx
        if (stroke != null) setStroke(strokePx, stroke)
    }

    private fun ripple(shape: GradientDrawable) = RippleDrawable(ColorStateList.valueOf(0x33000000), shape, null)

    fun matchWrap(c: Context, topDp: Int = 0) =
        LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(c, topDp) }

    /** A scrolling screen: a vertical column that keeps clear of the status and navigation bars. */
    fun screen(c: Context, content: LinearLayout.() -> Unit): ScrollView {
        val col = LinearLayout(c).apply { orientation = LinearLayout.VERTICAL; content() }
        val base = dp(c, 16)
        col.setPadding(base, base, base, base)
        val scroll = ScrollView(c).apply {
            setBackgroundColor(themedColor(c, R.color.screen_bg))
            clipToPadding = false
            addView(col)
        }
        ViewCompat.setOnApplyWindowInsetsListener(scroll) { v, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
            v.setPadding(bars.left, bars.top, bars.right, bars.bottom)
            insets
        }
        return scroll
    }

    fun card(c: Context, accent: Boolean = false): LinearLayout = LinearLayout(c).apply {
        orientation = LinearLayout.VERTICAL
        val radius = dp(c, 24).toFloat()
        val base = themedColor(c, R.color.card_bg)
        background = if (accent) {
            val a = themedColor(c, R.color.accent)
            GradientDrawable(GradientDrawable.Orientation.TL_BR, intArrayOf(
                androidx.core.graphics.ColorUtils.blendARGB(base, a, 0.22f),
                androidx.core.graphics.ColorUtils.blendARGB(base, a, 0.08f))).apply {
                cornerRadius = radius
                setStroke(dp(c, 1), androidx.core.graphics.ColorUtils.setAlphaComponent(a, 80))
            }
        } else shape(base, radius)
        val pad = dp(c, 18)
        setPadding(pad, pad, pad, pad)
        elevation = dp(c, 2).toFloat()
        layoutParams = matchWrap(c, 14)
    }

    fun sectionLabel(c: Context, text: String) = TextView(c).apply {
        this.text = text.uppercase()
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 12f)
        letterSpacing = 0.08f
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(themedColor(c, R.color.text_muted))
    }

    fun title(c: Context, text: String, sp: Float = 17f) = TextView(c).apply {
        this.text = text
        setTextSize(TypedValue.COMPLEX_UNIT_SP, sp)
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(themedColor(c, R.color.text_primary))
    }

    fun body(c: Context, text: String = "", sp: Float = 14f) = TextView(c).apply {
        this.text = text
        setTextSize(TypedValue.COMPLEX_UNIT_SP, sp)
        setTextColor(themedColor(c, R.color.text_secondary))
    }

    fun muted(c: Context, text: String = "", sp: Float = 13f) = TextView(c).apply {
        this.text = text
        setTextSize(TypedValue.COMPLEX_UNIT_SP, sp)
        setTextColor(themedColor(c, R.color.text_muted))
    }

    /** Full-width pill. Filled in the accent colour, or outlined. */
    fun pill(c: Context, label: String, filled: Boolean = true, heightDp: Int = 48): Button = Button(c).apply {
        text = label
        isAllCaps = false
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
        setTypeface(typeface, Typeface.BOLD)
        stateListAnimator = null
        minHeight = dp(c, heightDp)
        layoutParams = matchWrap(c, 10)
        val accent = themedColor(c, R.color.accent)
        val r = dp(c, 999).toFloat()
        if (filled) {
            background = ripple(shape(accent, r))
            setTextColor(themedColor(c, R.color.accent_fg))
        } else {
            background = ripple(shape(Color.TRANSPARENT, r, accent, dp(c, 1)))
            setTextColor(accent)
        }
    }

    fun chip(c: Context, label: String, color: Int): TextView = TextView(c).apply {
        text = label
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 12f)
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(color)
        gravity = Gravity.CENTER
        setPadding(dp(c, 10), dp(c, 5), dp(c, 10), dp(c, 5))
        background = shape(androidx.core.graphics.ColorUtils.setAlphaComponent(color, 40), dp(c, 999).toFloat())
    }

    /** A labelled text box on a soft rounded background. */
    fun field(c: Context, hint: String, value: String, secret: Boolean = false): EditText = EditText(c).apply {
        this.hint = hint
        setText(value)
        setSingleLine()
        inputType = InputType.TYPE_CLASS_TEXT or when {
            secret -> InputType.TYPE_TEXT_VARIATION_PASSWORD
            hint.startsWith("http") -> InputType.TYPE_TEXT_VARIATION_URI
            else -> 0
        }
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
        setTextColor(themedColor(c, R.color.text_primary))
        setHintTextColor(themedColor(c, R.color.text_muted))
        val p = dp(c, 14)
        setPadding(p, p, p, p)
        background = shape(themedColor(c, R.color.chip_off), dp(c, 14).toFloat())
        layoutParams = matchWrap(c, 6)
    }

    fun row(c: Context, topDp: Int = 8): LinearLayout = LinearLayout(c).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        layoutParams = matchWrap(c, topDp)
    }

    fun spacer(c: Context) = View(c).apply { layoutParams = LinearLayout.LayoutParams(0, 0, 1f) }
}
