package cn.edu.gzist.webvpntunnel.data

import org.json.JSONObject

data class LoginResponse(
    val success: Boolean,
    val error: String? = null,
    val message: String? = null,
    val url: String? = null,
    val phone: String? = null,
)

object LoginResponseParser {
    private val localePrefix = Regex("^\\[[A-Za-z][A-Za-z0-9_-]{0,15}\\]:\\s*")

    fun parse(body: String): LoginResponse {
        val json = JSONObject(body.trim())

        fun text(key: String): String? {
            if (!json.has(key) || json.isNull(key)) return null
            return json.optString(key, "").trim().takeIf { it.isNotEmpty() }
        }

        fun userMessage(): String? =
            text("message")?.replace(localePrefix, "")?.trim()?.takeIf { it.isNotEmpty() }

        // `url` is used by /do-login and one confirm path; `data` is used by
        // the other confirm handler in the page script.
        val url = text("url") ?: text("data")
        return LoginResponse(
            success = json.optBoolean("success", false),
            error = text("error"),
            message = userMessage(),
            url = url,
            phone = text("phone"),
        )
    }
}
