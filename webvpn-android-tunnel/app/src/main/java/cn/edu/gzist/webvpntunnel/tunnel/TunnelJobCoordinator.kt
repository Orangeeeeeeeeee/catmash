package cn.edu.gzist.webvpntunnel.tunnel

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * Serializes tunnel job replacement in [TunnelVpnService] with a generation
 * counter. A new job is installed before the previous one is cancelled, and
 * only the job that is still the current generation may run the service
 * cleanup (stopForeground/stopSelf). This closes the window where an old
 * job's finally block stopped a freshly started tunnel.
 */
internal class TunnelJobCoordinator {
    private val lock = Any()
    private var generation = 0L
    private var current: Job? = null

    fun isRunning(): Boolean = synchronized(lock) { current?.isActive == true }

    /**
     * Installs a new generation and cancels the previous job. [onCurrentFinished]
     * runs only when the started job is still the newest generation when it
     * ends, so a superseded job can never stop the service started after it.
     */
    fun start(
        scope: CoroutineScope,
        onCurrentFinished: () -> Unit,
        block: suspend (generation: Long) -> Unit,
    ): Job {
        val job: Job
        val previous: Job?
        synchronized(lock) {
            val generation = ++this.generation
            previous = current
            job = scope.launch(start = CoroutineStart.LAZY) {
                try {
                    block(generation)
                } finally {
                    val cleanup = synchronized(lock) {
                        if (this@TunnelJobCoordinator.generation == generation) {
                            current = null
                            true
                        } else {
                            false
                        }
                    }
                    if (cleanup) onCurrentFinished()
                }
            }
            current = job
        }
        previous?.cancel()
        job.start()
        return job
    }

    /** Invalidates the current job (if any) without triggering stale cleanup. */
    fun cancelCurrent(): Boolean {
        val running: Job?
        synchronized(lock) {
            generation++
            running = current
            current = null
        }
        running?.cancel()
        return running != null
    }
}
