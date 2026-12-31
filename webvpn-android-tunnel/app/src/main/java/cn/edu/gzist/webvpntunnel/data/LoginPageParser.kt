package cn.edu.gzist.webvpntunnel.data

data class LoginPage(
    val csrf: String,
    val captchaId: String,
    val needCaptcha: Boolean,
)

/**
 * Extracts the hidden fields that the browser would read from `/login`.
 *
 * The portal always sends `needCaptcha=false`; the server decides whether a
 * captcha is required after a failed attempt. [needCaptcha] is still parsed so
 * the form mirrors the page exactly.
 */
object LoginPageParser {
    private val inputTag = Regex("<input\\b[^>]*>", RegexOption.IGNORE_CASE)
    private val attribute = Regex(
        "([A-Za-z_:][-A-Za-z0-9_:.]*)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s>]+))",
    )

    fun parse(html: String): LoginPage {
        val inputs = inputTag.findAll(html).map { match ->
            buildMap {
                for (attr in attribute.findAll(match.value)) {
                    val name = attr.groupValues[1].lowercase()
                    val value = attr.groupValues[2]
                        .ifEmpty { attr.groupValues[3] }
                        .ifEmpty { attr.groupValues[4] }
                    put(name, value)
                }
            }
        }.toList()

        fun valueOf(name: String): String? =
            inputs.firstOrNull { it["name"].equals(name, ignoreCase = true) }?.get("value")

        val csrf = valueOf("_csrf")?.takeIf { it.isNotBlank() }
            ?: throw IllegalArgumentException("登录页缺少 _csrf")
        val captchaId = valueOf("captcha_id").orEmpty()
        val needCaptcha = valueOf("needCaptcha").equals("true", ignoreCase = true)
        return LoginPage(csrf = csrf, captchaId = captchaId, needCaptcha = needCaptcha)
    }
}
