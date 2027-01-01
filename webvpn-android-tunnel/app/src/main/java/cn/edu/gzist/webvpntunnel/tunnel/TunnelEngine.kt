package cn.edu.gzist.webvpntunnel.tunnel

import android.os.ParcelFileDescriptor
import android.system.Os
import android.system.OsConstants
import android.util.Log
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.produce
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.selects.select
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.IOException
import java.security.SecureRandom
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import kotlin.math.min

private class UnauthorizedTunnelException(message: String, cause: Throwable? = null) : IOException(message, cause)

internal class WebVpnSessionExpiredException(
    message: String,
    cause: Throwable? = null,
) : IOException(message, cause)

private class RateLimitedTunnelException(
    message: String,
    val retryAfterSeconds: Long?,
    cause: Throwable? = null,
) : IOException(message, cause)

@OptIn(ExperimentalCoroutinesApi::class)
object TunnelEngine {
    private const val PATH_WEBSOCKET = "/wv/ws"
    private const val UPLINK_BATCH_MS = 10L
    private const val CONNECT_TIMEOUT_MS = 20_000L
    private const val RECONNECT_INITIAL_MS = 500L
    private const val RECONNECT_MAX_MS = 5_000L
    private const val SESSION_STABLE_MS = 30_000L
    private const val WS_PING_INTERVAL_SECONDS = 25L
    private const val GCM_IV_BYTES = 12
    private const val GCM_TAG_BYTES = 16

    suspend fun run(prepared: PreparedTunnel, fd: ParcelFileDescriptor) {
        val input = FileInputStream(fd.fileDescriptor)
        val output = FileOutputStream(fd.fileDescriptor)
        // VpnService 返回的 TUN fd 可能带 O_NONBLOCK；FileInputStream 读到 EAGAIN 会退出。
        // 清掉非阻塞标志，让读取协程阻塞等待数据包。
        try {
            val flags = Os.fcntlInt(fd.fileDescriptor, OsConstants.F_GETFL, 0)
            Os.fcntlInt(fd.fileDescriptor, OsConstants.F_SETFL, flags and OsConstants.O_NONBLOCK.inv())
        } catch (e: Exception) {
            Log.w("TunnelEngine", "set tun blocking failed: ${e.message}", e)
        }
        val virtualIP = prepared.virtualIP.substringBefore('/')
        val encKey = deriveKey(prepared.token, "enc")
        val macKey = deriveKey(prepared.token, "mac")
        val frames = Channel<ByteArray>(512)
        // Session-scoped so a reconnect starts with a clean drop counter.
        val droppedUplink = AtomicLong(0L)
        val wsHttp = prepared.http.newBuilder()
            .protocols(listOf(Protocol.HTTP_1_1))
            .pingInterval(WS_PING_INTERVAL_SECONDS, TimeUnit.SECONDS)
            .readTimeout(0, TimeUnit.MILLISECONDS)
            .writeTimeout(0, TimeUnit.MILLISECONDS)
            .callTimeout(0, TimeUnit.MILLISECONDS)
            .build()
        val engineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val runJob = currentCoroutineContext()[Job]
        engineScope.launch {
            try {
                readTun(input, frames, droppedUplink)
            } finally {
                if (currentCoroutineContext().isActive) runJob?.cancel()
            }
        }
        try {
            sessionLoop(prepared, wsHttp, macKey, encKey, frames, output, virtualIP)
        } finally {
            engineScope.cancel()
            frames.close()
            try {
                fd.close()
            } catch (_: Exception) {
            }
        }
    }

    private fun readTun(input: FileInputStream, frames: Channel<ByteArray>, droppedUplink: AtomicLong) {
        val buf = ByteArray(MAX_PACKET_BYTES)
        while (!Thread.currentThread().isInterrupted) {
            val n = try {
                input.read(buf)
            } catch (e: Exception) {
                Log.w("TunnelEngine", "tun read failed: ${e.message}", e)
                -1
            }
            if (n <= 0) {
                Log.w("TunnelEngine", "tun reader ended n=$n")
                return
            }
            val pkt = trimIpv4Packet(buf, n) ?: continue
            if (!frames.trySend(pkt).isSuccess) {
                val count = droppedUplink.incrementAndGet()
                if (count == 1L || count % 100L == 0L) {
                    Log.w("TunnelEngine", "uplink queue full, dropped count=$count")
                }
            }
        }
    }

    private suspend fun sessionLoop(
        prepared: PreparedTunnel,
        http: OkHttpClient,
        macKey: ByteArray,
        encKey: ByteArray,
        frames: Channel<ByteArray>,
        output: FileOutputStream,
        virtualIP: String,
    ) {
        var backoff = RECONNECT_INITIAL_MS
        while (currentCoroutineContext().isActive) {
            val started = System.nanoTime()
            try {
                session(prepared, http, macKey, encKey, frames, output, virtualIP)
            } catch (e: CancellationException) {
                throw e
            } catch (e: WebVpnSessionExpiredException) {
                // The WebVPN reverse proxy no longer accepts the session
                // cookie for a new WebSocket handshake. Let the service
                // re-authenticate instead of retrying the same expired cookie.
                throw e
            } catch (e: UnauthorizedTunnelException) {
                // Device was removed or token revoked: stop reconnecting so we
                // do not hammer the gateway or confuse the user.
                throw e
            } catch (e: RateLimitedTunnelException) {
                currentCoroutineContext().ensureActive()
                Log.w("TunnelEngine", "网关限流: ${e.message}")
                e.retryAfterSeconds?.let { seconds ->
                    // Honor Retry-After, bounded by the reconnect ceiling.
                    backoff = maxOf(backoff, minOf(seconds * 1_000L, RECONNECT_MAX_MS))
                }
            } catch (e: Exception) {
                currentCoroutineContext().ensureActive()
                Log.w("TunnelEngine", "WebSocket 会话结束: ${e.message ?: e.javaClass.simpleName}")
            }
            if (!currentCoroutineContext().isActive) break
            val lasted = (System.nanoTime() - started) / 1_000_000
            if (lasted >= SESSION_STABLE_MS) backoff = RECONNECT_INITIAL_MS
            delay(backoff)
            backoff = min(backoff * 2, RECONNECT_MAX_MS)
        }
    }

    private suspend fun session(
        prepared: PreparedTunnel,
        http: OkHttpClient,
        macKey: ByteArray,
        encKey: ByteArray,
        frames: Channel<ByteArray>,
        output: FileOutputStream,
        virtualIP: String,
    ) {
        val listener = WsListener()
        val request = Request.Builder()
            .url(prepared.wsUrl)
            .apply {
                signedHeaders(macKey, "GET", PATH_WEBSOCKET, ByteArray(0), prepared.clientID)
                    .forEach { (key, value) -> header(key, value) }
            }
            .build()
        val ws = http.newWebSocket(request, listener)
        try {
            val opened = withTimeoutOrNull(CONNECT_TIMEOUT_MS) { listener.opened.await() }
            if (opened == null) throw IOException("连接网关 WebSocket 超时")
            coroutineScope {
                val writer = launch {
                    writeLoop(frames, ws, encKey)
                }
                val reader = launch {
                    readLoop(listener, output, virtualIP, encKey)
                }
                try {
                    val failure = listener.closed.await()
                    throw (failure ?: IOException("WebSocket 会话结束"))
                } finally {
                    writer.cancel()
                    reader.cancel()
                    listener.messages.cancel()
                    ws.cancel()
                }
            }
        } finally {
            ws.cancel()
        }
    }

    private suspend fun writeLoop(
        frames: Channel<ByteArray>,
        ws: WebSocket,
        encKey: ByteArray,
    ) {
        val batch = ArrayList<ByteArray>()
        var batchBytes = 0
        val random = SecureRandom()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val keySpec = SecretKeySpec(encKey, "AES")
        var nextSeq = 1L

        fun flush() {
            if (batch.isEmpty()) return
            // Empty batches are never sent; every message carries the sequence
            // number for this connection/direction.
            val plain = encodeSeqFrames(nextSeq, batch)
            nextSeq++
            val sealed = seal(cipher, keySpec, random, plain)
            batch.clear()
            batchBytes = 0
            if (!ws.send(sealed.toByteString())) {
                throw IOException("WebSocket 发送失败")
            }
        }

        // Wait passively while idle (zero periodic wakeups); only run the
        // batching delay once a packet has arrived.
        while (currentCoroutineContext().isActive) {
            val first = frames.receive()
            if (first.isNotEmpty() && first.size <= MAX_PACKET_BYTES) {
                batch.add(first)
                batchBytes = 2 + first.size
            }
            if (batch.isEmpty()) continue
            val deadline = System.nanoTime() + UPLINK_BATCH_MS * 1_000_000L
            while (batch.size < MAX_BATCH_PACKETS && batchBytes < MAX_BATCH_PLAIN_BYTES) {
                val remainMs = (deadline - System.nanoTime()) / 1_000_000L
                if (remainMs <= 0) break
                val next = withTimeoutOrNull(remainMs) { frames.receive() } ?: break
                if (next.isEmpty() || next.size > MAX_PACKET_BYTES) continue
                val size = 2 + next.size
                if (batchBytes + size > MAX_BATCH_PLAIN_BYTES) {
                    flush()
                }
                batch.add(next)
                batchBytes += size
            }
            flush()
        }
    }

    private suspend fun readLoop(
        listener: WsListener,
        output: FileOutputStream,
        virtualIP: String,
        encKey: ByteArray,
    ) {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val keySpec = SecretKeySpec(encKey, "AES")
        var expectedSeq = 1L
        var invalidCount = 0L
        var sourceSelfCount = 0L
        var broadcastCount = 0L
        var multicastCount = 0L
        var otherDestinationCount = 0L
        for (bytes in listener.messages) {
            val plain = open(cipher, keySpec, bytes)
            // Sequence mismatch throws and fails the session so it reconnects.
            val packets = decodeSeqFrames(plain, expectedSeq)
            expectedSeq++
            for (pkt in packets) {
                val trimmed = trimIpv4Packet(pkt, pkt.size)
                val reason = if (trimmed == null) {
                    DownlinkDropReason.INVALID_PACKET
                } else {
                    downlinkDropReason(trimmed, virtualIP)
                }
                if (reason != null) {
                    val count = when (reason) {
                        DownlinkDropReason.INVALID_PACKET -> ++invalidCount
                        DownlinkDropReason.SOURCE_SELF -> ++sourceSelfCount
                        DownlinkDropReason.BROADCAST_DESTINATION -> ++broadcastCount
                        DownlinkDropReason.MULTICAST_DESTINATION -> ++multicastCount
                        DownlinkDropReason.OTHER_DESTINATION -> ++otherDestinationCount
                    }
                    if (count == 1L || count % 100L == 0L) {
                        Log.w("TunnelEngine", "下行丢弃 ${reason.name} 累计=$count")
                    }
                    continue
                }
                // Invalid packets are skipped without failing the session.
                if (trimmed == null) continue
                output.write(trimmed)
                output.flush()
            }
        }
        throw IOException("WebSocket 下行通道已关闭")
    }

    private class WsListener : WebSocketListener() {
        val opened = CompletableDeferred<Unit>()
        val closed = CompletableDeferred<Throwable?>()
        val messages = Channel<ByteArray>(256)

        override fun onOpen(webSocket: WebSocket, response: Response) {
            Log.i("TunnelEngine", "WebSocket 已连接")
            opened.complete(Unit)
        }

        override fun onMessage(webSocket: WebSocket, text: String) {
            val error = IOException("WebSocket 收到非二进制消息")
            closed.complete(error)
            webSocket.close(1003, "binary only")
        }

        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            if (!messages.trySend(bytes.toByteArray()).isSuccess) {
                closed.complete(IOException("WebSocket 下行队列已满"))
                webSocket.cancel()
            }
        }

        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
            webSocket.close(1000, null)
        }

        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            val error = IOException("WebSocket 已关闭: $code $reason")
            if (!opened.isCompleted) opened.completeExceptionally(error)
            closed.complete(error)
        }

        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            val error = classifyWebSocketFailure(response, t)
            if (!opened.isCompleted) opened.completeExceptionally(error)
            closed.complete(error)
        }
    }

    /**
     * Classifies a failed WebSocket handshake. HTTP 3xx normally means the
     * WebVPN reverse proxy redirected to its login page because the WebVPN
     * session expired; the service must log in again before reconnecting.
     * A gateway 401 is different (our device token was rejected), so it must
     * still stop immediately instead of triggering a login loop.
     */
    internal fun classifyWebSocketFailure(response: Response?, t: Throwable): IOException {
        val code = response?.code
        if (code != null && code in 300..399) {
            return WebVpnSessionExpiredException(
                "WebVPN 会话已过期（HTTP $code），需要重新登录",
                t,
            )
        }
        return when (code) {
            401 -> UnauthorizedTunnelException(
                "设备认证失败（可能已被路由器删除或令牌已失效），请重新配对",
                t,
            )
            429 -> RateLimitedTunnelException(
                "WebSocket 连接被限流（HTTP 429）: ${t.message ?: t.javaClass.simpleName}",
                response?.header("Retry-After")?.let(::parseRetryAfterSeconds)?.toLong(),
                t,
            )
            else -> IOException(
                "WebSocket 连接失败${response?.let { " (HTTP ${it.code})" } ?: ""}: ${t.message ?: t.javaClass.simpleName}",
                t,
            )
        }
    }

    private fun deriveKey(token: String, label: String): ByteArray {
        return GatewaySigner.deriveKey(token, label)
    }

    private fun seal(cipher: Cipher, keySpec: SecretKeySpec, random: SecureRandom, plaintext: ByteArray): ByteArray {
        val nonce = ByteArray(GCM_IV_BYTES)
        random.nextBytes(nonce)
        cipher.init(Cipher.ENCRYPT_MODE, keySpec, GCMParameterSpec(128, nonce))
        val ct = cipher.doFinal(plaintext)
        return nonce + ct
    }

    private fun open(cipher: Cipher, keySpec: SecretKeySpec, blob: ByteArray): ByteArray {
        if (blob.size < GCM_IV_BYTES + GCM_TAG_BYTES) throw IllegalArgumentException("密文过短")
        cipher.init(Cipher.DECRYPT_MODE, keySpec, GCMParameterSpec(128, blob, 0, GCM_IV_BYTES))
        return cipher.doFinal(blob, GCM_IV_BYTES, blob.size - GCM_IV_BYTES)
    }

    private fun signedHeaders(
        macKey: ByteArray,
        method: String,
        uri: String,
        body: ByteArray,
        clientId: String,
    ): Map<String, String> =
        GatewaySigner.signedHeaders(macKey, method, uri, body, clientId)
}
