package cn.edu.gzist.webvpntunnel.tunnel

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelJobCoordinatorTest {
    @Test
    fun staleJobCannotRunCleanupForNewGeneration() = kotlinx.coroutines.runBlocking {
        val finished = mutableListOf<Long>()
        val gate1 = CompletableDeferred<Unit>()
        val gate2 = CompletableDeferred<Unit>()
        val started1 = CompletableDeferred<Long>()
        val coordinator = TunnelJobCoordinator()
        val scope = CoroutineScope(coroutineContext + Job())

        val job1 = coordinator.start(scope, { finished += 1L }) { gen ->
            started1.complete(gen)
            gate1.await()
        }
        assertEquals(1L, started1.await())
        assertTrue(coordinator.isRunning())

        val job2 = coordinator.start(scope, { finished += 2L }) { gen ->
            gate2.await()
            check(gen == 2L)
        }
        assertTrue(coordinator.isRunning())

        gate1.complete(Unit)
        job1.join()
        // Stale generation finished after being superseded: no cleanup fired.
        assertTrue(finished.isEmpty())
        assertTrue(coordinator.isRunning())

        gate2.complete(Unit)
        job2.join()
        assertEquals(listOf(2L), finished)
        assertFalse(coordinator.isRunning())
        scope.cancel()
    }

    @Test
    fun cancelCurrentInvalidatesJobAndSuppressesCleanup() = kotlinx.coroutines.runBlocking {
        val finished = mutableListOf<Long>()
        val started = CompletableDeferred<Unit>()
        val coordinator = TunnelJobCoordinator()
        val scope = CoroutineScope(coroutineContext + Job())

        val job = coordinator.start(scope, { finished += 1L }) {
            started.complete(Unit)
            awaitCancellation()
        }
        started.await()
        assertTrue(coordinator.isRunning())

        assertTrue(coordinator.cancelCurrent())
        assertFalse(coordinator.isRunning())
        job.join()
        assertTrue(finished.isEmpty())
        assertFalse(coordinator.cancelCurrent())
        scope.cancel()
    }

    @Test
    fun cleanupRunsOnceForLatestGeneration() = kotlinx.coroutines.runBlocking {
        val finished = mutableListOf<Long>()
        val coordinator = TunnelJobCoordinator()
        val scope = CoroutineScope(coroutineContext + Job())
        val release = CompletableDeferred<Unit>()
        val started = CompletableDeferred<Unit>()

        val job = coordinator.start(scope, { finished += 7L }) {
            started.complete(Unit)
            release.await()
        }
        started.await()
        assertFalse(finished.contains(7L))
        release.complete(Unit)
        job.join()

        assertEquals(listOf(7L), finished)
        assertFalse(coordinator.isRunning())
        scope.cancel()
    }
}
