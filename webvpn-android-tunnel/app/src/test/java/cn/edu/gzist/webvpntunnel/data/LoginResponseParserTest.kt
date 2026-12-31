package cn.edu.gzist.webvpntunnel.data

import org.json.JSONException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class LoginResponseParserTest {
    @Test
    fun parsesFailedCredentials() {
        val response = LoginResponseParser.parse(
            """{"success":false,"error":"INVALID_ACCOUNT","message":"账号或密码错误"}""",
        )

        assertFalse(response.success)
        assertEquals("INVALID_ACCOUNT", response.error)
        assertEquals("账号或密码错误", response.message)
        assertNull(response.url)
    }

    @Test
    fun stripsServerLocalePrefixFromMessage() {
        val response = LoginResponseParser.parse(
            """{"success":false,"error":"INVALID_ACCOUNT","message":"[local]:用户名或密码错误；还剩4次机会"}""",
        )
        assertEquals("用户名或密码错误；还剩4次机会", response.message)
    }

    @Test
    fun parsesConfirmRequired() {
        val response = LoginResponseParser.parse(
            """{"success":false,"error":"NEED_CONFIRM"}""",
        )
        assertEquals("NEED_CONFIRM", response.error)
    }

    @Test
    fun prefersUrlOverData() {
        val withUrl = LoginResponseParser.parse(
            """{"success":true,"url":"/url-path","data":"/data-path"}""",
        )
        assertEquals("/url-path", withUrl.url)
        assertTrue(withUrl.success)

        val withData = LoginResponseParser.parse(
            """{"success":true,"data":"/data-path"}""",
        )
        assertEquals("/data-path", withData.url)
    }

    @Test
    fun blankStringsBecomeNull() {
        val response = LoginResponseParser.parse(
            """{"success":false,"error":"X","message":"  ","url":"","phone":null}""",
        )
        assertEquals("X", response.error)
        assertNull(response.message)
        assertNull(response.url)
        assertNull(response.phone)
    }

    @Test
    fun invalidJsonIsRejected() {
        assertThrows(JSONException::class.java) {
            LoginResponseParser.parse("<html>not json</html>")
        }
    }
}
