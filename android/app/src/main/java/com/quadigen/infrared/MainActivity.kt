package com.quadigen.infrared

import android.app.Activity
import android.os.Bundle
import android.view.Gravity
import android.view.ViewGroup
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import java.io.File

class MainActivity : Activity() {
    private lateinit var editor: EditText
    private lateinit var output: TextView
    private lateinit var runButton: Button

    private external fun nativeRun(scriptPath: String): String

    companion object {
        init {
            System.loadLibrary("infrared")
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        editor = EditText(this).apply {
            setText(
                """print("Hello from Infrared on Android")
print("The Luau VM is running on ARM64.")"""
            )
            textSize = 14f
            gravity = Gravity.TOP or Gravity.START
            minLines = 12
            setHorizontallyScrolling(true)
            typeface = android.graphics.Typeface.MONOSPACE
        }

        output = TextView(this).apply {
            text = "ARM64 runtime ready. Press Run to execute Luau."
            textSize = 13f
            setPadding(12, 12, 12, 12)
        }

        runButton = Button(this).apply {
            text = "Run Luau"
            setOnClickListener { executeScript() }
        }

        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(16, 16, 16, 16)
            addView(editor, LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f
            ))
            addView(runButton, LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ))
            addView(ScrollView(this@MainActivity).apply {
                addView(output)
            }, LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 140
            ))
        }
        setContentView(layout)
    }

    private fun executeScript() {
        runButton.isEnabled = false
        output.text = "Running..."
        val source = editor.text.toString()
        Thread {
            val script = File(filesDir, "main.luau")
            val result = try {
                script.writeText(source)
                nativeRun(script.absolutePath)
            } catch (error: Throwable) {
                "Android host error: " + (error.message ?: error.javaClass.simpleName)
            }
            runOnUiThread {
                output.text = result
                runButton.isEnabled = true
            }
        }.start()
    }
}
